package proc

import (
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
)

// Run starts a configured command, sends it input, passes its output to read
// and waits for it to end. A process the worker left behind does not delay
// that for more than cmd.WaitDelay, although it holds the output open: it is
// stopped. One that writes elsewhere is left alone, unless the worker failed.
func Run(cmd *exec.Cmd, input string, read func(io.Reader) error) error {
	out, in := io.Pipe()
	cmd.Stdin, cmd.Stdout = strings.NewReader(input), in
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start worker: %w", err)
	}
	children := follow(cmd)
	defer children.close()
	done := make(chan error, 1)
	go func() {
		err := read(out)
		// The worker must never block on output nobody reads.
		_, _ = io.Copy(io.Discard, out)
		done <- err
	}()
	err := cmd.Wait()
	if err != nil {
		children.kill()
	}
	_ = in.Close()
	readErr := <-done
	if errors.Is(err, exec.ErrWaitDelay) {
		err = nil // The worker itself ended well.
	}
	return errors.Join(err, readErr)
}
