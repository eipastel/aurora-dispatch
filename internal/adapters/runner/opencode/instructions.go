package opencode

import "github.com/eipastel/aurora-dispatch/internal/core"

// SystemPrompt replaces opencode's built-in agent instructions for every
// run. It is the same worker instructions every harness uses.
const SystemPrompt = core.WorkerInstructions
