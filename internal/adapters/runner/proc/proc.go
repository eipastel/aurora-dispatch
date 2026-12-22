// Package proc stops a worker process together with every process it started.
package proc

import "time"

// WaitDelay bounds how long Wait blocks on the worker's pipes after a cancel
// or after the worker ended; a stuck child never holds a task longer.
const WaitDelay = 10 * time.Second
