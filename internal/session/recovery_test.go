package session

import (
	"context"
	"errors"
	"net"
	"testing"
	"testing/synctest"
	"time"
)

func TestRecoverExit(t *testing.T) {
	for _, failure := range []string{"timeout", "closed", "retry"} {
		t.Run(failure, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
			defer cancel()
			lost := make(chan struct{})
			first := &link{done: lost, replaced: make(chan struct{}), close: func() {}, dial: func(context.Context, string, string) (net.Conn, error) { return nil, context.DeadlineExceeded }}
			if failure != "timeout" {
				close(lost)
			}
			s := &Session{config: Config{Rotate: time.Hour, Drain: time.Minute}, refresh: make(chan *link, 1)}
			s.active.Store(first)
			left, right := net.Pipe()
			defer left.Close()
			defer right.Close()
			replacement := &link{close: func() {}, dial: func(context.Context, string, string) (net.Conn, error) { return left, nil }}
			done := make(chan error, 1)
			go func() {
				attempt := 0
				done <- s.run(ctx, func() {}, func(context.Context) (*link, error) {
					attempt++
					if failure == "retry" && attempt == 1 {
						return nil, errors.New("transient failure")
					}
					return replacement, nil
				})
			}()
			conn, err := s.Dial(ctx, "tcp", "1.1.1.1:443")
			if err != nil || conn != left {
				t.Fatal("failed to switch to replacement", err)
			}
			cancel()
			if err := <-done; !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
		})
	}
}

func TestDestinationFailureDoesNotRotate(t *testing.T) {
	failure := errors.New("exit rejected destination")
	s := &Session{refresh: make(chan *link, 1)}
	s.active.Store(&link{dial: func(context.Context, string, string) (net.Conn, error) { return nil, failure }})
	if _, err := s.Dial(t.Context(), "tcp", "1.1.1.1:443"); err != failure || len(s.refresh) > 0 {
		t.Fatal("unnecessary rotation", err)
	}
}

func TestIdleSessionRotatesUntilDisconnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		session := &Session{config: Config{Rotate: 13 * time.Minute, Drain: 65 * time.Second}}
		closed := 0
		create := func(context.Context) (*link, error) { return &link{close: func() { closed++ }}, nil }
		first, _ := create(ctx)
		first.replaced = make(chan struct{})
		session.active.Store(first)
		done := make(chan error, 1)
		rotations := 0
		go func() { done <- session.run(ctx, func() { rotations++ }, create) }()
		time.Sleep(24 * time.Hour)
		synctest.Wait()
		if rotations != 110 || session.active.Load() == nil {
			t.Fatalf("got %d rotations during a day without traffic", rotations)
		}
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) || closed != rotations+1 || session.active.Load() != nil {
			t.Fatalf("disconnect: %v, %d links closed", err, closed)
		}
	})
}
