package engine

import (
	"net/http"

	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/platform/bilibili"
	"keepin.my.id/desktop/internal/platform/douyin"
	"keepin.my.id/desktop/internal/platform/pinterest"
	"keepin.my.id/desktop/internal/platform/rednote"
	"keepin.my.id/desktop/internal/platform/shopee"
	"keepin.my.id/desktop/internal/platform/threads"
)

// siteReaders read, the same on every host, the platforms whose public pages
// name the video themselves. They share the connections of via, so that a
// change of network closes theirs too.
func siteReaders(via http.RoundTripper) map[link.Platform]Reader {
	d, b, t, p, s, r := douyin.New(), bilibili.New(), threads.New(), pinterest.New(), shopee.New(), rednote.New()
	for _, hc := range []*http.Client{d.HTTP, b.HTTP, t.HTTP, p.HTTP, s.HTTP, r.HTTP} {
		hc.Transport = via
	}
	return map[link.Platform]Reader{link.Douyin: d, link.Bilibili: b, link.Bstation: b, link.Threads: t,
		link.Pinterest: p, link.Shopee: s, link.RedNote: r}
}
