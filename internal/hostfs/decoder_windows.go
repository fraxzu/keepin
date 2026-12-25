//go:build windows

package hostfs

import (
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var procMFTEnumEx = windows.NewLazySystemDLL("mfplat.dll").NewProc("MFTEnumEx")

// PlaysH265 reports whether Windows can play H.265. Its decoder is no part
// of every Windows: some PCs come with it, the others get it from the Store
// ("HEVC Video Extensions"). It is taken to be missing where Windows cannot
// be asked, as in the N editions without Media Foundation.
func PlaysH265() bool { return hasDecoder("HEVC") }

// hasDecoder asks Media Foundation for a decoder of a video's FOURCC.
func hasDecoder(fourCC string) bool {
	if procMFTEnumEx.Find() != nil {
		return false
	}
	mediaType := func(cc string) windows.GUID {
		return windows.GUID{Data1: uint32(cc[0]) | uint32(cc[1])<<8 | uint32(cc[2])<<16 | uint32(cc[3])<<24,
			Data3: 0x10, Data4: [8]byte{0x80, 0, 0, 0xaa, 0, 0x38, 0x9b, 0x71}}
	}
	var (
		decoders = windows.GUID{Data1: 0xd6c02d4b, Data2: 0x6833, Data3: 0x45b4, // MFT_CATEGORY_VIDEO_DECODER
			Data4: [8]byte{0x97, 0x1a, 0x05, 0xa4, 0xb0, 0x4b, 0xab, 0x91}}
		input = [2]windows.GUID{mediaType("vids"), mediaType(fourCC)} // MFT_REGISTER_TYPE_INFO
		found *unsafe.Pointer                                         // IMFActivate**
		n     uint32
	)
	const allKinds = 0x7 // synchronous, asynchronous and hardware
	// 64-bit Windows takes a 16-byte structure passed by value by its address.
	hr, _, _ := procMFTEnumEx.Call(uintptr(unsafe.Pointer(&decoders)), allKinds, uintptr(unsafe.Pointer(&input)), 0,
		uintptr(unsafe.Pointer(&found)), uintptr(unsafe.Pointer(&n)))
	if int32(hr) < 0 || found == nil {
		return false
	}
	for _, it := range unsafe.Slice(found, n) {
		unknown := *(**[3]uintptr)(it) // QueryInterface, AddRef, Release
		syscall.SyscallN(unknown[2], uintptr(it))
	}
	windows.CoTaskMemFree(unsafe.Pointer(found))
	return n > 0
}
