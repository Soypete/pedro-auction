package report

import (
	"encoding/csv"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/Soypete/pedro-auction/internal/auction"
	"github.com/Soypete/pedro-auction/internal/eventlog"
)

func Paths(logPath string) []string {
	base := strings.TrimSuffix(logPath, filepath.Ext(logPath))
	return []string{base + "-items.csv", base + "-people.csv", base + "-history.csv"}
}

func Write(logPath string, events []auction.Event) error {
	rows, err := Replay(events)
	if err != nil {
		return err
	}
	tables := [][][]string{rows.Items, rows.People, rows.History}
	var failures []error
	for i, path := range Paths(logPath) {
		if err := replace(path, tables[i]); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func replace(path string, rows [][]string) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".auction-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	w := csv.NewWriter(f)
	for _, row := range rows {
		for i, cell := range row {
			row[i] = literal(cell)
		}
		if err = w.Write(row); err != nil {
			break
		}
	}
	w.Flush()
	if err = errors.Join(err, w.Error(), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// CSV quoting alone does not stop a spreadsheet evaluating a formula.
func literal(s string) string {
	trimmed := strings.TrimLeftFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) || r == '\ufeff' })
	if strings.ContainsAny(s[:len(s)-len(trimmed)], "\t\r\n") || strings.IndexAny(trimmed, "=+-@＝＋－＠") == 0 {
		return "'" + s
	}
	return s
}

// Rebuild is the offline -report path. It must not start an auction.
func Rebuild(path string) error {
	return eventlog.Inspect(path, func(events []auction.Event) error { return Write(path, events) })
}
