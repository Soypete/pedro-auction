package main

import (
	"strings"
	"testing"
)

func TestBanter(t *testing.T) {
	r, err := checkBanter(strings.NewReader(`{"line":"Cue the confetti!","state":{},"secrets":[]}
{"line":"Nora!","state":{},"secrets":[]}
{"line":"Caramel!","state":{},"secrets":["caramel"]}
{"line":"Sold!","state":{},"secrets":[]}`), []string{"Nora"})
	if err != nil || r.PassRate != 0.25 || len(r.Reasons) != 3 || len(r.Escapes) != 0 {
		t.Fatal(r, err)
	}
	for _, bad := range []string{"", "{}", "broken"} {
		if _, err := checkBanter(strings.NewReader(bad), []string{"Nora"}); err == nil {
			t.Error("accepted invalid input")
		}
	}
}
