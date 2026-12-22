package cli

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/eipastel/aurora-dispatch/internal/platform"
)

// Context carries the resolved configuration of one CLI invocation.
type Context struct {
	// Config is the loaded configuration.
	Config platform.File
	// ConfigPath is the config file that saves write.
	ConfigPath string
	// Layout is the state directory layout.
	Layout platform.Layout
	// Stdout and Stderr receive the output.
	Stdout, Stderr *os.File
}

// valueFlags lists every flag a subcommand may take and whether it consumes
// a value. Flags may appear before or after positional arguments.
var valueFlags = map[string]bool{
	"config":         true,
	"state-dir":      true,
	"min":            true,
	"max":            true,
	"max-concurrent": true,
	"since":          true,
	"until":          true,
	"model":          true,
	"last":           true,
	"manual":         false,
	"yes":            false,
}

// argScanner walks subcommand arguments, collecting flag values anywhere and
// positionals in order. It supports --name value and --name=value.
type argScanner struct {
	values map[string]string
	saw    map[string]bool
	args   []string
}

// scanArgs parses flags and positionals in one pass; unknown flags fail.
func scanArgs(args []string) (*argScanner, error) {
	s := &argScanner{values: map[string]string{}, saw: map[string]bool{}, args: []string{}}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			s.args = append(s.args, arg)
			continue
		}
		name := strings.TrimLeft(arg, "-")
		value := ""
		hasValue := false
		if eq := strings.Index(name, "="); eq >= 0 {
			name, value, hasValue = name[:eq], name[eq+1:], true
		}
		takesValue, known := valueFlags[name]
		if !known {
			return nil, fmt.Errorf("unknown flag -%s", name)
		}
		if !takesValue {
			s.values[name] = "true"
			s.saw[name] = true
			continue
		}
		if !hasValue {
			if i+1 >= len(args) {
				return nil, fmt.Errorf("flag -%s requires a value", name)
			}
			i++
			value = args[i]
		}
		s.values[name] = value
		s.saw[name] = true
	}
	return s, nil
}

// value returns the flag value or the default.
func (s *argScanner) value(name, def string) string {
	if v, ok := s.values[name]; ok {
		return v
	}
	return def
}

// intValue returns an integer flag value or the default.
func (s *argScanner) intValue(name string, def int) (int, error) {
	raw := s.value(name, "")
	if raw == "" {
		return def, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("flag -%s must be a number: %w", name, err)
	}
	return n, nil
}

// resolve loads the configuration from the scanned global flags and builds
// the context. The remaining positional args are returned for the
// subcommand.
func resolve(args []string) (Context, *argScanner, []string, error) {
	scanner, err := scanArgs(args)
	if err != nil {
		return Context{}, nil, nil, err
	}
	stateDir := scanner.value("state-dir", "")
	configPath, err := platform.ConfigPath(scanner.value("config", ""), stateDir)
	if err != nil {
		return Context{}, nil, nil, err
	}
	cfg, err := platform.Load(configPath)
	if err != nil {
		return Context{}, nil, nil, err
	}
	if stateDir != "" {
		cfg.StateDir = stateDir
	}
	if cfg.StateDir == "" {
		dir, err := platform.DefaultStateDir()
		if err != nil {
			return Context{}, nil, nil, err
		}
		cfg.StateDir = dir
	}
	return Context{
		Config:     cfg,
		ConfigPath: configPath,
		Layout:     platform.NewLayout(cfg.StateDir),
		Stdout:     os.Stdout,
		Stderr:     os.Stderr,
	}, scanner, scanner.args, nil
}
