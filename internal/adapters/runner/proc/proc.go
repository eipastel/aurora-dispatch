// Package proc stops a worker process together with every process it started.
package proc

import "time"

// WaitDelay bounds how long Wait blocks on the worker's pipes after a
// cancel; a stuck child never holds a stop for longer than this.
const WaitDelay = 10 * time.Second
