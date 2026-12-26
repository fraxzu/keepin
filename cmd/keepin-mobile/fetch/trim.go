package main

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
)

const sites = "yt_dlp/extractor/"

// keptSites are yt-dlp's modules for the sites the app gives it, and for
// those a post on X or Instagram may lead to. The other 1,900 are most of
// yt-dlp's size, and Keepin sends it no link of theirs.
// yt-dlp itself loads adobepass and afreecatv.
var keptSites = []string{
	"__init__", "adobepass", "afreecatv", "bilibili", "common", "commonmistakes", "commonprotocols", "dailymotion", "extractors", "facebook", "generic", "imgur",
	"instagram", "lazy_extractors", "openload", "reddit", "soundcloud", "streamable", "tiktok", "twitch", "twitter", "unsupported", "vimeo",
}

var (
	// unused is what yt-dlp never loads: Python's debugger and help, the
	// Python versions of modules that are here compiled, the tables of
	// character sets no site Keepin reads uses, tests, and the wheels' lists.
	unused = regexp.MustCompile(`^(_pydecimal|_pyio|doctest|pdb|pydoc|turtle)\.py$|^xmlrpc/|` +
		`^encodings/(big5|charmap_|cp\d|euc_|gb|hp_roman8|hz|iso2022|iso8859_|johab|koi8|kz1048|mac_|palmos|ptcp154|shift_jis|tis_620)|` +
		`^certifi/tests/|\.dist-info/(METADATA|RECORD|WHEEL|entry_points\.txt|top_level\.txt)$`)
	usedAll = []string{"encodings/cp437.py", "encodings/cp1252.py", "encodings/iso8859_1.py", "encodings/iso8859_15.py"}

	lazyClass = regexp.MustCompile(`(?m)^class (\w+)\(([\w, ]+)\):\n    _module = 'yt_dlp\.extractor\.(\w+)[\w.]*'\n(?:(?:    .*)?\n)*`)
	lookup    = regexp.MustCompile(`(?m)^_CLASS_LOOKUP = \{(.*)\}$`)
	// Another site's module, named from beside it, from a folder in there,
	// and from the rest of yt-dlp.
	fromSites = map[string]*regexp.Regexp{
		"yt_dlp/extractor":         regexp.MustCompile(`(?m)^from \.(\w+)[\w.]* import`),
		"yt_dlp/extractor/youtube": regexp.MustCompile(`(?m)^from \.\.(\w+)[\w.]* import`),
	}
	fromRest = regexp.MustCompile(`(?m)^from (?:\.+|yt_dlp\.)extractor\.(\w+)[\w.]* import`)
	imports  = regexp.MustCompile(`(?m)^(?:import|from) (\w+)`)
)

func keptSite(module string) bool { return module == "youtube" || slices.Contains(keptSites, module) }

// trim leaves out of code what the app never runs. It fails when what is left
// needs a module that is gone, as a new version of yt-dlp may.
func trim(code map[string][]byte) error {
	gone := map[string]bool{}
	for name := range code {
		site, isSite := strings.CutPrefix(name, sites)
		module, _, _ := strings.Cut(strings.TrimSuffix(site, ".py"), "/")
		if isSite && !keptSite(module) || unused.MatchString(name) && !slices.Contains(usedAll, name) {
			delete(code, name)
			if top, _, sub := strings.Cut(strings.TrimSuffix(name, ".py"), "/"); !sub || top == "xmlrpc" {
				gone[top] = true
			}
		}
	}
	for _, name := range keptSites {
		if code[sites+name+".py"] == nil {
			return fmt.Errorf("yt-dlp has no %s any more", name)
		}
	}
	lazy, err := trimLazy(string(code[sites+"lazy_extractors.py"]))
	if err != nil {
		return err
	}
	code[sites+"lazy_extractors.py"] = []byte(lazy)
	for name, b := range code {
		if path.Ext(name) != ".py" {
			continue
		}
		for _, m := range imports.FindAllSubmatch(b, -1) {
			if gone[string(m[1])] {
				return fmt.Errorf("%s needs %s, which is left out", name, m[1])
			}
		}
		found := fromRest.FindAllSubmatch(b, -1)
		if in := fromSites[path.Dir(name)]; in != nil {
			found = append(found, in.FindAllSubmatch(b, -1)...)
		}
		for _, m := range found {
			module := string(m[1])
			if !keptSite(module) {
				return fmt.Errorf("%s needs the site %s, which is left out", name, module)
			}
		}
	}
	return nil
}

// trimLazy takes the sites left out from yt-dlp's list of them, which holds a
// class for each and a table of all.
func trimLazy(s string) (string, error) {
	left := map[string]bool{}
	s = lazyClass.ReplaceAllStringFunc(s, func(class string) string {
		m := lazyClass.FindStringSubmatch(class)
		if !keptSite(m[3]) {
			return ""
		}
		left[m[1]] = true
		return class
	})
	table := lookup.FindStringSubmatch(s)
	if table == nil {
		return "", fmt.Errorf("yt-dlp's list of sites is not as expected")
	}
	var entries []string
	for _, e := range strings.Split(table[1], ", ") {
		if _, class, _ := strings.Cut(e, ": "); left[class] {
			entries = append(entries, e)
		}
	}
	for _, need := range []string{"GenericIE", "InstagramIE", "TwitterIE", "YoutubeIE"} {
		if !left[need] {
			return "", fmt.Errorf("yt-dlp's list of sites has no %s", need)
		}
	}
	for _, m := range lazyClass.FindAllStringSubmatch(s, -1) {
		for _, base := range strings.Split(m[2], ", ") {
			if !left[base] && !strings.HasPrefix(base, "LazyLoad") {
				return "", fmt.Errorf("yt-dlp's %s is built on %s, which is left out", m[1], base)
			}
		}
	}
	return strings.Replace(s, table[0], "_CLASS_LOOKUP = {"+strings.Join(entries, ", ")+"}", 1), nil
}
