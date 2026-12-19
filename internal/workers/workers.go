// Translated from app/utils/workers.py.
//
// Signal handling (SIGHUP, SIGTERM and SIGINT) is not here. ADR 0019 says that the server
// handles SIGTERM and SIGINT and stops the workers. The server cancels the context of
// RunForever. This replaces the stop event of the original.
//
// TODO(port): the original also stops the worker on SIGHUP. ADR 0019 does not name SIGHUP.
// Does the server cancel the context on SIGHUP too?
package workers

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/nevkontakte/microblog.go/internal/database"
)

// Worker processes the messages of one queue. T is the row struct of the queue.
type Worker[T any] interface {
	ProcessMessage(ctx context.Context, session *database.Session, message *T) error
	// GetNextMessage returns nil, nil when the queue has no message.
	GetNextMessage(ctx context.Context, session *database.Session) (*T, error)
	Startup(ctx context.Context, session *database.Session) error
}

// BaseWorker gives the default Startup. A worker embeds it.
type BaseWorker struct{}

// Startup does nothing.
func (BaseWorker) Startup(ctx context.Context, session *database.Session) error {
	return nil
}

// mainLoop runs until ctx is done. It returns the first error of the worker.
func mainLoop[T any](ctx context.Context, w Worker[T], session *database.Session) error {
	for ctx.Err() == nil {
		nextMessage, err := w.GetNextMessage(ctx, session)
		if err != nil {
			return fmt.Errorf("get next message: %w", err)
		}
		sleep := 2 * time.Second
		if nextMessage != nil {
			if err := w.ProcessMessage(ctx, session, nextMessage); err != nil {
				return fmt.Errorf("process message: %w", err)
			}
			sleep = 500 * time.Millisecond
		}
		select {
		case <-ctx.Done():
		case <-time.After(sleep):
		}
	}
	return ctx.Err()
}

// RunForever runs the worker until ctx is done, or until the loop of the worker fails. The
// worker has one session for all its life.
//
// Like the original, it logs an error of the loop and does not return it.
func RunForever[T any](ctx context.Context, w Worker[T]) error {
	session := database.NewSession()
	loopCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	if err := w.Startup(loopCtx, session); err != nil {
		return errors.Join(fmt.Errorf("start the worker: %w", err), session.Close())
	}
	loopResult := make(chan error, 1)
	go func() { loopResult <- mainLoop(loopCtx, w, session) }()

	var loopErr error
	loopEnded := false
	done, pending := "[until_stopped]", "[main_loop]"
	select {
	case <-ctx.Done():
	case loopErr = <-loopResult:
		loopEnded = true
		done, pending = "[main_loop]", "[until_stopped]"
	}
	slog.InfoContext(ctx, fmt.Sprintf("Waiting for tasks to finish done=%v/pending=%v", done, pending))
	// The original counts every task of the process. Only the pending task of the pair is known here.
	slog.InfoContext(ctx, "Cancelling 1 tasks")
	cancel()

	// TODO(port): the original closes the session before it waits for the cancelled tasks.
	// A *database.Session is not safe for concurrent use, so the port waits first, and
	// closes the session only when the loop has ended. When the loop does not end within 15 s,
	// the port never closes the session (a leak), where the original always does.
	if !loopEnded {
		select {
		case loopErr = <-loopResult:
		case <-time.After(15 * time.Second):
			slog.InfoContext(ctx, "Tasks failed to cancel")
			slog.InfoContext(ctx, "stopping loop")
			return nil
		}
	}
	if loopErr != nil && !errors.Is(loopErr, context.Canceled) {
		slog.ErrorContext(ctx, "main loop failed", "err", loopErr)
	}

	slog.InfoContext(ctx, "stopping loop")
	if err := session.Close(); err != nil {
		return fmt.Errorf("close the session of the worker: %w", err)
	}
	return nil
}

// PORT STATUS: confidence=medium todos=2
