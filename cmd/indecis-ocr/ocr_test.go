package main

import "testing"

func TestParseMixEntry(t *testing.T) {
	for _, c := range []struct {
		entry          string
		patterns       string
		share, augment float64
		ok             bool
	}{
		{"a/*.lines=0.3", "a/*.lines", 0.3, 0, true},
		{"a.lines,b.lines=0.3@0.7", "a.lines,b.lines", 0.3, 0.7, true},
		{"a=0.3@1", "a", 0.3, 1, true},
		{"a=b/*.lines=0.3@0.7", "a=b/*.lines", 0.3, 0.7, true},
		{"a", "", 0, 0, false},
		{"=0.3", "", 0, 0, false},
		{" =0.3@0.7", "", 0, 0, false},
		{"a=", "", 0, 0, false},
		{"a=0", "", 0, 0, false},
		{"a=1", "", 0, 0, false},
		{"a=1.5", "", 0, 0, false},
		{"a=NaN", "", 0, 0, false},
		{"a=0.3@", "", 0, 0, false},
		{"a=0.3@0", "", 0, 0, false},
		{"a=0.3@1.2", "", 0, 0, false},
		{"a=0.3@NaN", "", 0, 0, false},
		{"a=0.3@Inf", "", 0, 0, false},
	} {
		patterns, share, augment, err := parseMixEntry(c.entry)
		if (err == nil) != c.ok {
			t.Errorf("%q: error %v, want ok %v", c.entry, err, c.ok)
			continue
		}
		if patterns != c.patterns || share != c.share || augment != c.augment {
			t.Errorf("%q: %q %v %v, want %q %v %v", c.entry, patterns, share, augment, c.patterns, c.share, c.augment)
		}
	}
}
