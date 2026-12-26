package main

import (
	"strings"
	"testing"
)

const lazy = `import re

class LazyLoadExtractor(metaclass=LazyLoadMetaClass):
    _module = None

    def suitable(cls, url):
        return True


class LazyLoadSearchExtractor(LazyLoadExtractor):
    pass


class YoutubeIE(LazyLoadExtractor):
    _module = 'yt_dlp.extractor.youtube'
    IE_NAME = 'youtube'

    @classmethod
    def suitable(cls, url):
        return False


class OtherSearchIE(LazyLoadExtractor, LazyLoadSearchExtractor):
    _module = 'yt_dlp.extractor.other'
    IE_NAME = 'other'


class InstagramIE(LazyLoadExtractor):
    _module = 'yt_dlp.extractor.instagram'


class TwitterIE(LazyLoadExtractor):
    _module = 'yt_dlp.extractor.twitter'


class GenericIE(LazyLoadExtractor):
    _module = 'yt_dlp.extractor.generic'


_CLASS_LOOKUP = {'YoutubeIE': YoutubeIE, 'OtherSearchIE': OtherSearchIE, 'InstagramIE': InstagramIE, 'TwitterIE': TwitterIE, 'GenericIE': GenericIE}
`

func sample() map[string][]byte {
	code := map[string][]byte{}
	for _, name := range keptSites {
		code[sites+name+".py"] = []byte("from .common import InfoExtractor\n")
	}
	code[sites+"lazy_extractors.py"] = []byte(lazy)
	for _, name := range []string{
		sites + "other.py", sites + "youtube/_video.py", "json/__init__.py", "turtle.py", "encodings/cp437.py", "encodings/cp874.py", "encodings/utf_8.py", "xmlrpc/client.py",
		"yt_dlp-1.dist-info/METADATA", "yt_dlp-1.dist-info/licenses/LICENSE",
	} {
		code[name] = nil
	}
	return code
}

func TestTrim(t *testing.T) {
	code := sample()
	if err := trim(code); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{
		sites + "other.py": false, sites + "youtube/_video.py": true, sites + "instagram.py": true, "json/__init__.py": true, "turtle.py": false,
		"encodings/cp437.py": true, "encodings/cp874.py": false, "encodings/utf_8.py": true, "xmlrpc/client.py": false,
		"yt_dlp-1.dist-info/METADATA": false, "yt_dlp-1.dist-info/licenses/LICENSE": true,
	} {
		if _, ok := code[name]; ok != want {
			t.Errorf("%s: kept %v", name, ok)
		}
	}
	got := string(code[sites+"lazy_extractors.py"])
	if strings.Contains(got, "OtherSearchIE") || !strings.Contains(got, "{'YoutubeIE': YoutubeIE, 'InstagramIE': InstagramIE, 'TwitterIE': TwitterIE, 'GenericIE': GenericIE}") {
		t.Errorf("the list of sites:\n%s", got)
	}
	if want := strings.Replace(strings.Replace(lazy, "'OtherSearchIE': OtherSearchIE, ", "", 1), "class OtherSearchIE(LazyLoadExtractor, LazyLoadSearchExtractor):\n    _module = 'yt_dlp.extractor.other'\n    IE_NAME = 'other'\n\n\n", "", 1); got != want {
		t.Errorf("more than the other site changed:\n%s", got)
	}
}

// A yt-dlp whose kept part needs what is left out must not ship.
func TestTrimFailsOnWhatIsMissing(t *testing.T) {
	for name, edit := range map[string]func(map[string][]byte){
		"a site's module": func(c map[string][]byte) { c[sites+"twitter.py"] = []byte("from .other import OtherIE\n") },
		"a downloader":    func(c map[string][]byte) { c["yt_dlp/downloader/x.py"] = []byte("from ..extractor.other import f\n") },
		"a module":        func(c map[string][]byte) { c["yt_dlp/utils.py"] = []byte("import turtle\n") },
		"a renamed site":  func(c map[string][]byte) { delete(c, sites+"instagram.py") },
		"a base class": func(c map[string][]byte) {
			c[sites+"lazy_extractors.py"] = []byte(strings.Replace(lazy, "class TwitterIE(LazyLoadExtractor)", "class TwitterIE(OtherSearchIE)", 1))
		},
		"another list": func(c map[string][]byte) { c[sites+"lazy_extractors.py"] = []byte("x = 1\n") },
	} {
		c := sample()
		edit(c)
		if trim(c) == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
