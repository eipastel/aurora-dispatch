package opencode

import (
	"bufio"
	"context"
	"fmt"
	"os/exec"
	"strings"
)

// AvailableModels returns the model ids the harness can reach, one per
// line, in the order the harness prints them. Credentials stay inside the
// opencode CLI; aurora-dispatch only reads the id list.
func AvailableModels(ctx context.Context, binary string) ([]string, error) {
	if binary == "" {
		binary = "opencode"
	}
	cmd := exec.CommandContext(ctx, binary, "models")
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("opencode: list models: %w", err)
	}
	var ids []string
	scanner := bufio.NewScanner(strings.NewReader(string(out)))
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		id := strings.TrimSpace(scanner.Text())
		if id == "" {
			continue
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// ValidateModelID reports whether id is in the available list. Ids may
// contain more than one slash: the provider prefix and the vendor model id
// are separated from each other by slashes too.
func ValidateModelID(available []string, id string) error {
	if id == "" {
		return fmt.Errorf("model id is required")
	}
	if strings.Count(id, "/") < 1 {
		return fmt.Errorf("model id %q must be <provider>/<model>", id)
	}
	for _, candidate := range available {
		if candidate == id {
			return nil
		}
	}
	return fmt.Errorf("model %q is not reachable by the harness; pick one from aurora-dispatch models available", id)
}
