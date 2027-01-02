package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	auroramcp "github.com/eipastel/aurora-dispatch/internal/adapters/mcp"
)

// headerTimeout bounds how long a client may take to send its headers.
const headerTimeout = 10 * time.Second

// listenLocal opens the address of the shared server. Whoever reaches it can
// run tasks as this user, so only loopback addresses are accepted.
func listenLocal(addr string) (net.Listener, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("-http %q: %w", addr, err)
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		return nil, fmt.Errorf("-http %q: use a loopback address, for example 127.0.0.1:4517", addr)
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("-http: %w", err)
	}
	return listener, nil
}

// runHTTP serves every agent session from this process until ctx ends. It
// returns errNewVersion when another version was installed and no task runs.
func (a *app) runHTTP(ctx context.Context, listener net.Listener) error {
	return a.serve(ctx, func(opts []auroramcp.Option) error {
		server := &http.Server{
			Handler: auroramcp.HTTPHandler(func() *auroramcp.Server {
				return auroramcp.New(a.engine, a.logger, opts...)
			}),
			ReadHeaderTimeout: headerTimeout,
		}
		// Close, not Shutdown: open sessions keep a stream that never ends.
		stop := context.AfterFunc(ctx, func() { _ = server.Close() })
		defer stop()
		var outdated atomic.Bool
		stopWatch := startMaintenance(ctx, idleCheckInterval, a.logger, func(ctx context.Context) error {
			if a.replaced(ctx) && a.engine.Idle() {
				outdated.Store(true)
				return server.Close()
			}
			return nil
		})
		defer stopWatch()
		if err := server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		if outdated.Load() {
			return errNewVersion
		}
		return nil
	})
}
