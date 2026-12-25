package auction

import (
	"os"
	"testing"
)

// The sample at the top of the repository must always load.
func TestSamplePrizesFile(t *testing.T) {
	f, err := os.Open("../../prizes.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := LoadPrizes(f); err != nil {
		t.Fatal(err)
	}
}
