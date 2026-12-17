package link

import (
	"testing"

	"keepin.my.id/desktop/internal/apperr"
)

// The acceptance example of PRD 4.2: one YouTube video, two TikTok videos,
// an empty line and an unsupported domain.
func TestLinesAcceptanceExample(t *testing.T) {
	text := "https://youtu.be/aqz-KE-bpKQ\r\nhttps://vt.tiktok.com/ZSabc/\r\n\r\nhttps://www.tiktok.com/@a/video/2\r\nhttps://example.com/x.mp4\r\n"
	lines := Lines(text)
	if !IsBulk(lines) {
		t.Fatal("five lines with links should take the bulk flow")
	}
	if len(lines) != 4 {
		t.Fatalf("%d lines, want 4 (the empty one skipped)", len(lines))
	}
	ok, problems := 0, 0
	for _, l := range lines {
		if l.OK() {
			ok++
		} else {
			problems++
		}
	}
	if ok != 3 || problems != 1 {
		t.Fatalf("ok %d, problems %d; want 3 and 1", ok, problems)
	}
	if lines[3].No != 5 || lines[3].Problem != apperr.Unsupported {
		t.Fatalf("unsupported line = %+v", lines[3])
	}
	if lines[2].No != 4 || lines[2].Link.Platform != TikTok {
		t.Fatalf("numbers must count the empty line: %+v", lines[2])
	}
}

func TestLinesSingleWithCaption(t *testing.T) {
	text := "Tonton ini ya\nhttps://youtu.be/aqz-KE-bpKQ\nbagus banget"
	if IsBulk(Lines(text)) {
		t.Fatal("one link with a caption of several lines is a single link")
	}
}

func TestLinesProblems(t *testing.T) {
	lines := Lines("https://youtu.be/aqz-KE-bpKQ https://youtu.be/jNQXAC9IVRw\njust words\nhttps://youtu.be/jNQXAC9IVRw")
	if !lines[0].Several || lines[0].Problem != apperr.InvalidLink {
		t.Errorf("several URLs on a line: %+v", lines[0])
	}
	if lines[1].Problem != apperr.InvalidLink || lines[1].Several {
		t.Errorf("a line without a link: %+v", lines[1])
	}
	if !lines[2].OK() || lines[2].Link.ID != "jNQXAC9IVRw" {
		t.Errorf("valid line: %+v", lines[2])
	}
	if !IsBulk(lines) {
		t.Error("two lines with URLs are a bulk paste")
	}
}
