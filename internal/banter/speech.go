package banter

import (
	"errors"
	"time"

	"github.com/Soypete/pedro-auction/internal/voice"
)

// Used only by the pool's single worker. Count actual generation attempts,
// never cache hits or time spent waiting for the model.
type speech struct {
	generator voice.Generator
	bad       int // slow or failed in a row; after two there are no more new jokes
}

func (s *speech) Generate(text, out string) error {
	if s.bad >= 2 {
		return errors.New("live speech suspended")
	}
	start := time.Now()
	err := s.generator.Generate(text, out)
	if err != nil || time.Since(start) > 8*time.Second {
		s.bad++
	} else {
		s.bad = 0
	}
	return err
}
