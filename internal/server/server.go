package server

import (
	"context"
	"log"
	"net/http"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"goecs-web/internal/librespeed"
)

type server struct {
	ctx        context.Context
	enginePath string
	speedtest  *librespeed.Service
	workers    sync.WaitGroup
	sessions   sessionStore

	// mu guards the state, the current run's cancellation and the last plan edit.
	mu    sync.Mutex
	state State
	stop  context.CancelFunc
	undo  *planUndo
}

// Serve uses the working directory for the state index and all run files.
func Serve(ctx context.Context) error {
	addr, err := listenAddress()
	if err != nil {
		return err
	}
	path, err := exec.LookPath("goecs")
	if err != nil {
		return err
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s := &server{ctx: ctx, enginePath: path, speedtest: librespeed.New(ctx, ".")}
	defer s.speedtest.Close()
	if err := s.sessions.load(); err != nil {
		return err
	}
	if err := s.restore(); err != nil {
		return err
	}
	srv := http.Server{
		Addr:              addr,
		Handler:           http.NewCrossOriginProtection().Handler(s),
		ReadHeaderTimeout: 5 * time.Second,
	}
	s.workers.Go(s.schedule)
	go func() {
		<-ctx.Done()
		srv.Shutdown(context.Background())
	}()
	log.Print(addr)
	if err := srv.ListenAndServe(); err != http.ErrServerClosed {
		return err
	}
	// A handler already holding mu may still be launching the last worker.
	s.mu.Lock()
	s.mu.Unlock()
	s.workers.Wait()
	return nil
}
