//go:build windows

package hostfs

import (
	"context"
	"errors"
	"fmt"
	"image"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	shell32                         = windows.NewLazySystemDLL("shell32.dll")
	procSHCreateItemFromParsingName = shell32.NewProc("SHCreateItemFromParsingName")

	gdi32                  = windows.NewLazySystemDLL("gdi32.dll")
	procCreateCompatibleDC = gdi32.NewProc("CreateCompatibleDC")
	procDeleteDC           = gdi32.NewProc("DeleteDC")
	procDeleteObject       = gdi32.NewProc("DeleteObject")
	procGetDIBits          = gdi32.NewProc("GetDIBits")
	procGetObject          = gdi32.NewProc("GetObjectW")
)

// itemImageFactory is the COM interface IShellItemImageFactory.
type itemImageFactory struct {
	vtbl *struct {
		queryInterface, addRef, release uintptr
		getImage                        uintptr
	}
}

var iidItemImageFactory = windows.GUID{Data1: 0xbcc18b79, Data2: 0xba16, Data3: 0x442f,
	Data4: [8]byte{0x80, 0xc4, 0x8a, 0x59, 0xc3, 0x0c, 0x46, 0x3b}}

const (
	// thumbnailOnly (SIIGBF_THUMBNAILONLY) refuses the icon of the file's
	// type where there is no picture of its content.
	thumbnailOnly = 0x8
	// maxThumbnail refuses a bitmap far larger than was asked for.
	maxThumbnail = 4096
	// onDemand marks a file whose content is elsewhere (OneDrive's files on
	// demand): reading it would download it.
	onDemand = windows.FILE_ATTRIBUTE_OFFLINE | windows.FILE_ATTRIBUTE_RECALL_ON_OPEN | windows.FILE_ATTRIBUTE_RECALL_ON_DATA_ACCESS
)

// Thumbnail returns the picture Windows itself shows for a saved media file,
// no longer than side, in the file's own proportions. The Shell gives up on
// nothing by itself: when ctx ends first, Thumbnail returns and leaves the
// thread that waits for the Shell behind, to end once the Shell answers.
func Thumbnail(ctx context.Context, path string, side int) (image.Image, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	type answer struct {
		img image.Image
		err error
	}
	got := make(chan answer, 1)
	go func() {
		// Even looking whether a file is there can hang on a network drive.
		if err := mediaFile(path); err != nil {
			got <- answer{err: err}
			return
		}
		img, err := shellThumbnail(path, side)
		got <- answer{img, err}
	}()
	select {
	case a := <-got:
		return a.img, a.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// shellThumbnail asks the Shell on a thread of its own, set up for COM only
// as long as that takes.
func shellThumbnail(path string, side int) (image.Image, error) {
	name, err := windows.UTF16PtrFromString(filepath.Clean(path))
	if err != nil {
		return nil, err
	}
	attrs, err := windows.GetFileAttributes(name)
	if err != nil {
		return nil, err
	}
	if attrs&onDemand != 0 {
		return nil, errors.New("hostfs: the file's content is not on this computer")
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	switch err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE); err {
	case nil, syscall.Errno(windows.S_FALSE): // S_FALSE: it was set up already, and counts this one too
		defer windows.CoUninitialize()
	case syscall.Errno(windows.RPC_E_CHANGED_MODE): // set up in another way, which serves as well
	default:
		return nil, fmt.Errorf("hostfs: COM: %w", err)
	}

	var item *itemImageFactory
	hr, _, _ := procSHCreateItemFromParsingName.Call(uintptr(unsafe.Pointer(name)), 0,
		uintptr(unsafe.Pointer(&iidItemImageFactory)), uintptr(unsafe.Pointer(&item)))
	if int32(hr) < 0 || item == nil {
		return nil, fmt.Errorf("hostfs: no shell item: %#x", uint32(hr))
	}
	defer syscall.SyscallN(item.vtbl.release, uintptr(unsafe.Pointer(item)))

	var bitmap windows.Handle
	// The SIZE of 64-bit Windows travels in one register, its width first.
	size := uintptr(uint64(uint32(side))<<32 | uint64(uint32(side)))
	hr, _, _ = syscall.SyscallN(item.vtbl.getImage, uintptr(unsafe.Pointer(item)), size, thumbnailOnly,
		uintptr(unsafe.Pointer(&bitmap)))
	if int32(hr) < 0 || bitmap == 0 {
		return nil, fmt.Errorf("hostfs: no thumbnail: %#x", uint32(hr))
	}
	defer procDeleteObject.Call(uintptr(bitmap))
	return bitmapImage(bitmap)
}

// bitmapInfo is BITMAPINFOHEADER.
type bitmapInfo struct {
	size                         uint32
	width, height                int32
	planes, bitCount             uint16
	compression, sizeImage       uint32
	xPelsPerMeter, yPelsPerMeter int32
	clrUsed, clrImportant        uint32
}

// bitmapImage copies a GDI bitmap. GDI knows which way up its rows are and
// is asked for them from the top. The alpha is left out: Windows leaves it
// at 0 for pictures that have none, and the others lie on black.
func bitmapImage(bitmap windows.Handle) (image.Image, error) {
	var b struct { // BITMAP
		kind, width, height, widthBytes int32
		planes, bitsPixel               uint16
		bits                            uintptr
	}
	if n, _, _ := procGetObject.Call(uintptr(bitmap), unsafe.Sizeof(b), uintptr(unsafe.Pointer(&b))); n == 0 {
		return nil, errors.New("hostfs: not a bitmap")
	}
	w, h := int(b.width), int(max(b.height, -b.height))
	if w <= 0 || h <= 0 || w > maxThumbnail || h > maxThumbnail {
		return nil, fmt.Errorf("hostfs: a thumbnail of %d by %d", w, h)
	}
	dc, _, _ := procCreateCompatibleDC.Call(0)
	if dc == 0 {
		return nil, errors.New("hostfs: no device context")
	}
	defer procDeleteDC.Call(dc)
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	info := struct {
		head   bitmapInfo
		colors [4]uint32
	}{head: bitmapInfo{width: int32(w), height: int32(-h), planes: 1, bitCount: 32}} // a negative height: from the top
	info.head.size = uint32(unsafe.Sizeof(info.head))
	if n, _, _ := procGetDIBits.Call(dc, uintptr(bitmap), 0, uintptr(h), uintptr(unsafe.Pointer(&img.Pix[0])),
		uintptr(unsafe.Pointer(&info)), 0); int(n) != h {
		return nil, errors.New("hostfs: the thumbnail could not be read")
	}
	for i := 0; i < len(img.Pix); i += 4 { // blue, green, red, unused
		img.Pix[i], img.Pix[i+2], img.Pix[i+3] = img.Pix[i+2], img.Pix[i], 0xff
	}
	return img, nil
}
