package console

import (
	"os"
	"os/signal"
	"sync"
	"syscall"
)

// once returns a function that calls quit the first time only. Windows may
// deliver two events at the same time, so it is safe to call concurrently.
func once(quit func()) func() { return sync.OnceFunc(quit) }

// quitOnSignal calls quit on the first request to end the program and ignores
// the next ones, so that closing is not cut short.
func quitOnSignal(quit func()) {
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-signals
		quit()
	}()
}
