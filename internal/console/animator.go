package console

import (
	"fmt"
	"io"
	"sync"
	"time"
)

const (
	defaultAnimationDelay = 300 * time.Millisecond
	defaultAnimationTick  = 120 * time.Millisecond
	waitingAnimationDelay = 300 * time.Millisecond
	resumeAnimationDelay  = 180 * time.Millisecond
)

type StatusAnimator struct {
	mu      sync.Mutex
	out     io.Writer
	theme   Theme
	stopCh  chan struct{}
	running bool
}

func NewStatusAnimator(out io.Writer, theme Theme) *StatusAnimator {
	return &StatusAnimator{
		out:   out,
		theme: theme,
	}
}

func (a *StatusAnimator) StartDelayed(message string, delay time.Duration) {
	a.start(message, delay)
}

func (a *StatusAnimator) StartNow(message string) {
	a.start(message, 0)
}

func (a *StatusAnimator) Stop() {
	if a == nil {
		return
	}

	a.mu.Lock()
	stopCh := a.stopCh
	a.stopCh = nil
	a.running = false
	a.mu.Unlock()

	if stopCh != nil {
		close(stopCh)
	}
}

func (a *StatusAnimator) start(message string, delay time.Duration) {
	if a == nil || a.out == nil {
		return
	}

	a.Stop()

	stopCh := make(chan struct{})

	a.mu.Lock()
	a.stopCh = stopCh
	a.running = true
	a.mu.Unlock()

	go a.run(stopCh, message, delay, time.Now())
}

func (a *StatusAnimator) run(stopCh chan struct{}, message string, delay time.Duration, startedAt time.Time) {
	if delay <= 0 {
		delay = 0
	}

	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-timer.C:
	case <-stopCh:
		a.clearLine()
		return
	}

	ticker := time.NewTicker(defaultAnimationTick)
	defer ticker.Stop()

	frames := []string{"-", "\\", "|", "/"}
	index := 0

	for {
		a.render(frames[index%len(frames)], message, startedAt)
		index++

		select {
		case <-ticker.C:
		case <-stopCh:
			a.clearLine()
			return
		}
	}
}

func (a *StatusAnimator) render(frame, message string, startedAt time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.running || a.out == nil {
		return
	}
	line := fmt.Sprintf("\r\033[2K[%s] %s%s", frame, message, statusElapsedSuffix(time.Since(startedAt)))
	_, _ = io.WriteString(a.out, a.theme.Info(line))
}

func (a *StatusAnimator) clearLine() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.out == nil {
		return
	}
	_, _ = io.WriteString(a.out, "\r\033[2K")
}

func statusElapsedSuffix(elapsed time.Duration) string {
	if elapsed < time.Second {
		return ""
	}
	totalSeconds := int(elapsed.Round(time.Second) / time.Second)
	if totalSeconds < 60 {
		return fmt.Sprintf(" · %ds", totalSeconds)
	}
	minutes := totalSeconds / 60
	seconds := totalSeconds % 60
	return fmt.Sprintf(" · %dm%02ds", minutes, seconds)
}
