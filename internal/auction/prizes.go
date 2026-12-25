package auction

import (
	"bufio"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

const lots = 29

var prizeHeader = []string{"lot", "name", "wrapped", "secret_contents", "clue"}

// LoadPrizes reads prizes.csv: lots 1 to 29, once each, in any order. It accepts
// what spreadsheets write (a byte order mark, TRUE for true). It refuses a
// wrapped prize whose public name or clue contains its contents.
func LoadPrizes(r io.Reader) ([]Prize, error) {
	in := bufio.NewReader(r)
	if bom, _ := in.Peek(3); string(bom) == "\ufeff" {
		in.Discard(3)
	}
	rows := csv.NewReader(in)
	rows.FieldsPerRecord = len(prizeHeader)
	header, err := rows.Read()
	if errors.Is(err, io.EOF) {
		return nil, errors.New("the file is empty")
	}
	if err != nil {
		return nil, err
	}
	if !slices.Equal(header, prizeHeader) {
		return nil, fmt.Errorf("header is %q, want %q", strings.Join(header, ","), strings.Join(prizeHeader, ","))
	}
	var prizes []Prize
	seen := map[int]bool{}
	for {
		row, err := rows.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		p, err := parsePrize(row)
		if err == nil && seen[p.Lot] {
			err = fmt.Errorf("lot %d is there twice", p.Lot)
		}
		if err != nil {
			line, _ := rows.FieldPos(0)
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		seen[p.Lot] = true
		prizes = append(prizes, p)
	}
	if len(prizes) != lots {
		return nil, fmt.Errorf("%d prizes, want %d", len(prizes), lots)
	}
	return prizes, nil
}

func parsePrize(row []string) (Prize, error) {
	for i := range row {
		row[i] = strings.TrimSpace(row[i])
	}
	lot, err := strconv.Atoi(row[0])
	if err != nil || lot < 1 || lot > lots {
		return Prize{}, fmt.Errorf("lot is %q, want 1 to %d", row[0], lots)
	}
	p := Prize{Lot: lot, Name: row[1], SecretContents: row[3], Clue: row[4]}
	switch strings.ToLower(row[2]) {
	case "true":
		p.Wrapped = true
	case "false":
	default:
		return Prize{}, fmt.Errorf("lot %d: wrapped is %q, want true or false", lot, row[2])
	}
	if p.Name == "" {
		return Prize{}, fmt.Errorf("lot %d has no name", lot)
	}
	if p.Wrapped {
		if p.SecretContents == "" {
			return Prize{}, fmt.Errorf("lot %d is wrapped but has no secret_contents", lot)
		}
		public := strings.ToLower(p.Name + "\n" + p.Clue)
		if strings.Contains(public, strings.ToLower(p.SecretContents)) {
			return Prize{}, fmt.Errorf("lot %d is wrapped, but its name or clue gives away the contents", lot)
		}
	}
	return p, nil
}
