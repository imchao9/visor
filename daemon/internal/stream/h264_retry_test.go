package stream

import (
	"context"
	"fmt"
	"io"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

func TestH264CaptureRetryBackoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		var launches []time.Duration
		var restarts []time.Duration
		retryH264Capture(t.Context(), "test", func() {
			restarts = append(restarts, time.Since(start))
		}, func() error {
			launches = append(launches, time.Since(start))
			switch len(launches) {
			case 1:
				return io.EOF
			case 2:
				return fmt.Errorf("capture stopped: %w", io.ErrUnexpectedEOF)
			case 3, 4:
				return io.EOF
			default:
				return nil // Intentional stop from the frame consumer.
			}
		})
		want := []time.Duration{0, 700 * time.Millisecond, 2200 * time.Millisecond, 5200 * time.Millisecond, 8200 * time.Millisecond}
		if !slices.Equal(launches, want) || !slices.Equal(restarts, want[1:]) {
			t.Fatalf("launches = %v, restarts = %v, want %v and %v", launches, restarts, want, want[1:])
		}
	})
}

func TestH264CaptureRetryResetsAfterHealthyRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		var launches []time.Duration
		retryH264Capture(t.Context(), "test", nil, func() error {
			launches = append(launches, time.Since(start))
			switch len(launches) {
			case 3:
				time.Sleep(5 * time.Second)
			case 5:
				return nil
			}
			return io.EOF
		})
		want := []time.Duration{0, 700 * time.Millisecond, 2200 * time.Millisecond, 7900 * time.Millisecond, 9400 * time.Millisecond}
		if !slices.Equal(launches, want) {
			t.Fatalf("launches = %v, want %v", launches, want)
		}
	})
}

func TestH264CaptureRetryCancelsDuringBackoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan struct{})
		var launches, restarts int
		go func() {
			defer close(done)
			retryH264Capture(ctx, "test", func() {
				restarts++
			}, func() error {
				launches++
				return io.EOF
			})
		}()

		synctest.Wait()
		cancelledAt := time.Now()
		cancel()
		<-done
		if launches != 1 || restarts != 0 || time.Since(cancelledAt) != 0 {
			t.Fatalf("backoff cancellation: %d launches, %d restarts, stopped after %s", launches, restarts, time.Since(cancelledAt))
		}
	})
}
