// Command fakeopencode stands in for the opencode CLI in the cli tests.
package main

import (
	"fmt"
	"io"
	"os"
	"slices"
)

func main() {
	if len(os.Args) < 2 {
		os.Exit(2)
	}
	switch os.Args[1] {
	case "models":
		fmt.Println("free/alpha\n\nfree/limited\nfree/broken")
	case "run":
		_, _ = io.Copy(io.Discard, os.Stdin)
		model := os.Args[slices.Index(os.Args, "--model")+1]
		switch model {
		case "free/alpha":
			fmt.Println(`{"type":"text","part":{"type":"text","text":"OK"}}`)
			fmt.Println(`{"type":"step_finish","part":{"tokens":{"input":7,"output":2}}}`)
			return
		case "free/limited":
			fmt.Println(`{"type":"error","error":{"type":"provider.free-limit","message":"Free usage limit reached.","status":429}}`)
		default:
			fmt.Println(`{"type":"error","error":{"type":"provider.error","message":"model not found","status":404}}`)
		}
		os.Exit(1)
	default:
		os.Exit(2)
	}
}
