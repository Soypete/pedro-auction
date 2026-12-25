package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var sayCall = regexp.MustCompile(`(?s)(?:execFileSync|execFile|spawnSync|spawn|exec\.Command|exec\.CommandContext)\([^)]*?["']say["'].{0,200}`)
var sayInShell = regexp.MustCompile(`(?m)(?:^|[;&|(])[ \t]*say[ \t].*$`)

// loud finds what would play sound through the Mac's speakers, where people
// would hear it and the real microphone could pick it up.
func loud(ext, source string) string {
	calls := sayCall.FindAllString(source, -1)
	if ext == ".sh" {
		calls = sayInShell.FindAllString(source, -1)
	}
	switch {
	case strings.Contains(source, "--headless") && !strings.Contains(source, "--mute-audio"):
		return "starts Chrome without --mute-audio"
	case strings.Contains(source, "afplay"):
		return "uses afplay"
	}
	for _, call := range calls {
		if !regexp.MustCompile(`["'\s]-o["'\s]`).MatchString(call) {
			return "uses say without -o"
		}
	}
	return ""
}

func TestTestsMakeNoSound(t *testing.T) {
	for source, want := range map[string]bool{
		`spawn(chrome, ['--headless'])`: true, `spawn(chrome, ['--headless', '--mute-audio'])`: false,
		`execFileSync("say", ["hi"])`: true, "execFileSync(\n'say',\n['-v', 'Samantha', '-o', file, text])": false,
		"say hello": true, "say -o x.aiff hello": false, "afplay x.wav": true,
	} {
		ext := ".mjs"
		if strings.HasPrefix(source, "say ") {
			ext = ".sh"
		}
		if got := loud(ext, source) != ""; got != want {
			t.Errorf("loud(%q) = %v", source, got)
		}
	}
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != "." && (strings.HasPrefix(d.Name(), ".") || slices.Contains([]string{"node_modules", "cache", "data"}, d.Name())) {
				return filepath.SkipDir
			}
			return nil
		}
		if path == "quiet_test.go" || !slices.Contains([]string{".go", ".js", ".mjs", ".cjs", ".ts", ".sh"}, filepath.Ext(path)) {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if why := loud(filepath.Ext(path), string(b)); why != "" {
			t.Errorf("%s %s", path, why)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
