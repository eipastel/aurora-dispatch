// Command fakeclaude imitates the claude CLI stream-json output for tests.
package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func main() {
	_, _ = io.Copy(io.Discard, os.Stdin)
	ws := os.Getenv("AURORA_WORKSPACE")
	file := filepath.Join(ws, "out.txt")
	rate := func(weekly float64) {
		fmt.Printf(`{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","unifiedWindows":{"five_hour":{"utilization":0.02,"status":"allowed"},"seven_day":{"utilization":%v,"status":"allowed"}}}}`+"\n", weekly)
	}
	switch os.Getenv("FAKE_MODE") {
	case "args":
		var prompt []byte
		for i, arg := range os.Args[:len(os.Args)-1] {
			if arg == "--append-system-prompt-file" {
				prompt, _ = os.ReadFile(os.Args[i+1])
			}
		}
		fmt.Printf(`{"type":"result","subtype":"success","is_error":false,"result":%q,"num_turns":1}`+"\n",
			fmt.Sprint(len(prompt), "|", strings.Join(os.Args[1:], " ")))
	case "cap":
		rate(0.40)
		time.Sleep(60 * time.Second)
	case "limit":
		fmt.Println(`{"type":"result","subtype":"success","is_error":true,"result":"You've hit your usage limit for this window","num_turns":1,"usage":{"input_tokens":3,"output_tokens":1}}`)
		os.Exit(1)
	case "api-error":
		fmt.Println(`{"type":"result","subtype":"success","is_error":true,"result":"API Error: 500 {\"type\":\"api_error\"}","num_turns":1}`)
		os.Exit(1)
	case "bad-request":
		fmt.Println(`{"type":"result","subtype":"success","is_error":true,"result":"API Error: 400 prompt is too long","num_turns":1}`)
		os.Exit(1)
	default:
		fmt.Printf(`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Write","id":"t1","input":{"file_path":%q,"content":"hello"}}]}}`+"\n", filepath.ToSlash(file))
		fmt.Println(`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"ok"}]}}`)
		fmt.Printf(`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Edit","id":"t2","input":{"file_path":%q}}]}}`+"\n", filepath.ToSlash(filepath.Join(ws, "never.txt")))
		fmt.Println(`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t2","is_error":true,"content":"no such file"}]}}`)
		rate(0.10)
		fmt.Println(`{"type":"result","subtype":"success","is_error":false,"result":"wrote the file","num_turns":2,"usage":{"input_tokens":10,"output_tokens":4,"cache_read_input_tokens":7,"cache_creation_input_tokens":5}}`)
	}
}
