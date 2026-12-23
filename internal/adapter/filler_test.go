package adapter

import "testing"

func TestIsDegenerateToolFiller(t *testing.T) {
	wantTrue := []string{
		"",
		" ",
		"\n",
		"\r\n\t ",
		".",
		"..",
		"...",
		"…",
		"。",
		"·",
		"•",
		" .\n",
		"\n...\n",
	}
	for _, s := range wantTrue {
		if !IsDegenerateToolFiller(s) {
			t.Errorf("IsDegenerateToolFiller(%q) = false, want true", s)
		}
	}

	wantFalse := []string{
		"....",
		".gitignore",
		"./run.sh",
		"Done.",
		"OK",
		"1",
		"好",
		"- item",
		"```",
		"\n\n已完成",
		"a.",
	}
	for _, s := range wantFalse {
		if IsDegenerateToolFiller(s) {
			t.Errorf("IsDegenerateToolFiller(%q) = true, want false", s)
		}
	}
}
