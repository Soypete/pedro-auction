package main

import (
	"strings"
	"testing"

	"github.com/Soypete/pedro-auction/internal/voice"
)

func TestPublicCatalog(t *testing.T) {
	lots, err := readLots(strings.NewReader("clue,secret_contents,wrapped,name,lot\nBoom!,PRIVATE_XYZZY,true,Rocket,7\n"))
	if err != nil {
		t.Fatal(err)
	}
	players, err := readNames("../../players.csv")
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string]string{}
	for _, line := range voice.AllLines(lots, players) {
		if strings.Contains(line.Key+line.Text, "PRIVATE_XYZZY") {
			t.Fatal("secret reached catalog")
		}
		keys[line.Key] = line.Text
	}
	if !strings.Contains(keys["intro/7"], "Rocket! Boom!") {
		t.Fatal(keys["intro/7"])
	}
	seen := map[string]bool{}
	for _, name := range players {
		id := strings.ToLower(name)
		seen[id] = true
		for _, key := range []string{"name/" + id, "sold/" + id + "/1", "sold/" + id + "/2"} {
			if !strings.Contains(keys[key], name) {
				t.Fatal(key)
			}
		}
	}
	if len(seen) != 29 {
		t.Fatal(len(seen))
	}
}

func TestReportsAllMissing(t *testing.T) {
	err := run("../../internal/voice/testdata/prizes.csv", "../../players.csv", "sold,bid", voice.Cache{Dir: t.TempDir()})
	if err == nil || strings.Count(err.Error(), "missing voice generator") != 161 {
		t.Fatal(err)
	}
}
