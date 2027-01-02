package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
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

// runHTTP serves every agent session from this process until ctx ends.
func (a *app) runHTTP(ctx context.Context, listener net.Listener) error {
	return a.serve(ctx, func(opts []auroramcp.Option) error {
		opts = append(opts, auroramcp.WithSharedProcess())
		server := &http.Server{
			Handler: auroramcp.HTTPHandler(func() *auroramcp.Server {
				return auroramcp.New(a.engine, a.logger, opts...)
			}),
			ReadHeaderTimeout: headerTimeout,
		}
		// Close, not Shutdown: open sessions keep a stream that never ends.
		stop := context.AfterFunc(ctx, func() { _ = server.Close() })
		defer stop()
		if err := server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	})
}
