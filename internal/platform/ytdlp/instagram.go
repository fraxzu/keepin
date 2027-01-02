package ytdlp

import (
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/platform"
	"keepin.my.id/desktop/internal/platform/webpage"
)

// yt-dlp fails on a post of Instagram without a video, unless it is told not
// to mind: then its answer holds each picture under the thumbnails of a post,
// or of an entry of one, that has no format.

// keepPictures has yt-dlp answer for such a post.
const keepPictures = "--ignore-no-formats-error"

// instagramFiles are the servers of Instagram's pictures.
var instagramFiles = []string{"cdninstagram.com", "fbcdn.net"}

// instagramPictures reads the pictures of a post of Instagram out of yt-dlp's
// answer, nil for a post with a video or one whose pictures cannot all be
// read.
func instagramPictures(in info, l link.Link) *platform.Media {
	entries := in.Entries
	if len(entries) == 0 {
		entries = []info{in}
	}
	var list []platform.Photo
	for _, e := range entries {
		// A video keeps its length even where no format of it was read.
		if len(e.Formats) > 0 || e.Duration > 0 {
			return nil
		}
		address := instagramPicture(e.Thumbnails)
		if address == "" {
			return nil
		}
		list = append(list, platform.Photo{URL: address})
	}
	if in.ID == "" {
		return nil
	}
	if in.WebpageURL != "" {
		if got, err := link.Parse(in.WebpageURL); err != nil || got.Platform != l.Platform {
			return nil
		}
	}
	title := strings.TrimSpace(in.Title)
	// yt-dlp names every single post a video.
	if by, ok := strings.CutPrefix(title, "Video by "); ok {
		title = "Post by " + by
	}
	return &platform.Media{
		Platform: string(l.Platform), ID: in.ID, PageURL: l.URL,
		Title: webpage.Title(title, "Instagram "+in.ID), Author: in.Uploader,
		Thumbnails: platform.PhotoThumbnails(list), Streams: platform.PhotoStreams(list), FetchedAt: time.Now(), Route: Route,
	}
}

var (
	cropped = regexp.MustCompile(`^c\d+\.\d+\.`)
	scaled  = regexp.MustCompile(`^[ps](\d+)x\d+$`)
)

// instagramPicture picks the whole picture at its largest among the addresses
// of one, "" for none. The answer gives no sizes: the address tells in its stp
// parameter how the server cuts and scales the file, as in
// "c0.135.1080.1080a_dst-jpg_e35_s640x640", and says nothing of a size for the
// file as it was posted.
func instagramPicture(thumbnails []thumb) string {
	best, bestWhole, bestSide := "", false, 0
	for _, t := range thumbnails {
		u, err := url.Parse(t.URL)
		if err != nil || !webpage.OnHost(u, instagramFiles...) {
			continue
		}
		whole, side := true, math.MaxInt
		for _, step := range strings.Split(u.Query().Get("stp"), "_") {
			if cropped.MatchString(step) {
				whole = false
			} else if m := scaled.FindStringSubmatch(step); m != nil {
				side, _ = strconv.Atoi(m[1])
			}
		}
		if best == "" || whole && !bestWhole || whole == bestWhole && side > bestSide {
			best, bestWhole, bestSide = t.URL, whole, side
		}
	}
	return best
}
