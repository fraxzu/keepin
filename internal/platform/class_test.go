package platform

import "testing"

// A cropped video is named as the 16:9 one of its length, as YouTube does;
// a shape that fits no known class keeps its short side.
func TestClassOf(t *testing.T) {
	for _, c := range []struct{ w, h, want int }{
		{1920, 1080, 1080}, {1080, 1920, 1080}, {3840, 2160, 2160}, {7680, 4320, 4320},
		{3840, 1646, 2160}, {2560, 1098, 1440}, {1920, 800, 1080}, {1280, 548, 720}, {854, 366, 480}, {640, 274, 360}, {426, 182, 240}, {256, 110, 144},
		{1080, 2400, 1080},                 // a phone's long screen
		{576, 1024, 576}, {576, 1248, 576}, // TikTok
		{1440, 1080, 1080}, {640, 480, 480}, // 4:3
		{854, 480, 480}, {852, 480, 480}, {426, 240, 240}, {1920, 1088, 1088}, {1, 1, 1}, {0, 0, 0},
	} {
		if got := ClassOf(c.w, c.h); got != c.want {
			t.Errorf("%dx%d is %d, want %d", c.w, c.h, got, c.want)
		}
	}
}
