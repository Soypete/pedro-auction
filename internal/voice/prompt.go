package voice

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// FitPrompt runs only during offline preparation. Preserve pitch and every
// word, including the final command. Recheck existing clips on a rerun.
func (c Cache) FitPrompt(l Line) error {
	path := c.path(l)
	var d time.Duration
	if err := inspectWAV(path, &d); err != nil {
		return err
	}
	if d < 2500*time.Millisecond {
		return nil
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".prompt-*.wav")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err = f.Close(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tempo := fmt.Sprintf("atempo=%.5f", d.Seconds()/2.32)
	if err = exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-y", "-i", path, "-af", tempo, tmp).Run(); err != nil {
		return fmt.Errorf("shorten prompt: %w", err)
	}
	if err = inspectWAV(tmp, &d); err != nil {
		return err
	}
	if d >= 2500*time.Millisecond {
		return fmt.Errorf("prompt still too long: %v", d)
	}
	return os.Rename(tmp, path)
}

// Prompts lists only playable cached reminders. No generation on the clock.
func (a *Announcer) Prompts() map[string][]string {
	out := map[string][]string{}
	for _, group := range []string{"first", "next", "steal", "name", "payout"} {
		for i := 1; i <= 3; i++ {
			l, ok := a.lines[fmt.Sprintf("prompt/%s/%d", group, i)]
			if !ok {
				continue
			}
			var d time.Duration
			path := a.cache.path(l)
			if inspectWAV(path, &d) == nil && d < 2500*time.Millisecond {
				out[group] = append(out[group], "/audio/"+filepath.Base(path))
			}
		}
	}
	return out
}
