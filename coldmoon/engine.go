package coldmoon

import (
	"fmt"
	"io"
	"strings"
)

// ExecutionEngine selects the execution tier used for ordinary JavaScript and
// TypeScript scripts and functions. EngineJIT is the default; EngineAST serves
// as the spec oracle and transparent per-function fallback.
type ExecutionEngine uint8

const (
	EngineAST ExecutionEngine = iota
	EngineVM
	EngineJIT
)

// String returns the canonical CLI/diagnostic name of the execution engine.
func (e ExecutionEngine) String() string {
	switch e {
	case EngineAST:
		return "ast"
	case EngineVM:
		return "vm"
	case EngineJIT:
		return "jit"
	default:
		return fmt.Sprintf("ExecutionEngine(%d)", e)
	}
}

// ParseExecutionEngine parses "ast", "vm", or "jit" (case-insensitive).
func ParseExecutionEngine(name string) (ExecutionEngine, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "ast":
		return EngineAST, nil
	case "vm":
		return EngineVM, nil
	case "jit":
		return EngineJIT, nil
	default:
		return EngineAST, fmt.Errorf("unknown execution engine %q (expected \"ast\", \"vm\", or \"jit\")", name)
	}
}

// EngineConfig controls the experimental bytecode VM and Tier-2 JIT engine.
type EngineConfig struct {
	Mode              ExecutionEngine
	JITThreshold      int
	MaxDeopts         int
	DisableUnboxedJIT bool
	DumpBytecode      io.Writer
	DumpIR            io.Writer
}

func (c EngineConfig) jitThreshold() int {
	if c.JITThreshold <= 0 {
		return 16
	}
	return c.JITThreshold
}

func (c EngineConfig) maxDeopts() int {
	if c.MaxDeopts <= 0 {
		return 3
	}
	return c.MaxDeopts
}

// EngineStats records observable counters for the experimental VM and JIT tiers.
type EngineStats struct {
	BytecodeCompiled   int64 `json:"bytecodeCompiled"`
	BytecodeFallbacks  int64 `json:"bytecodeFallbacks"`
	VMCalls            int64 `json:"vmCalls"`
	JITCompiled        int64 `json:"jitCompiled"`
	JITUnboxedCompiled int64 `json:"jitUnboxedCompiled"`
	JITCalls           int64 `json:"jitCalls"`
	JITDeopts          int64 `json:"jitDeopts"`
	ICHits             int64 `json:"icHits"`
	ICMisses           int64 `json:"icMisses"`
}

// SetExecutionEngine selects the Agent's execution tier without altering other
// engine configuration fields.
func (a *Agent) SetExecutionEngine(mode ExecutionEngine) {
	a.engineConfig.Mode = mode
}

// ExecutionEngine returns the Agent's active execution tier.
func (a *Agent) ExecutionEngine() ExecutionEngine {
	return a.engineConfig.Mode
}

// SetEngineConfig replaces the Agent's experimental VM/JIT configuration.
func (a *Agent) SetEngineConfig(cfg EngineConfig) {
	a.engineConfig = cfg
}

// EngineConfig returns a copy of the Agent's VM/JIT configuration.
func (a *Agent) EngineConfig() EngineConfig {
	return a.engineConfig
}

// EngineStats returns a snapshot of VM/JIT counters collected by this Agent.
func (a *Agent) EngineStats() EngineStats {
	return a.engineStats
}

// ResetEngineStats clears all VM/JIT counters on this Agent.
func (a *Agent) ResetEngineStats() {
	a.engineStats = EngineStats{}
}

// SetJITPipeline installs a custom Tier-2 IR optimization pipeline.
func (a *Agent) SetJITPipeline(p *IRPipeline) {
	a.jitPipeline = p
}

// JITPipeline returns the active Tier-2 IR pipeline, initializing the default
// pipeline lazily.
func (a *Agent) JITPipeline() *IRPipeline {
	if a.jitPipeline == nil {
		a.jitPipeline = DefaultIRPipeline()
	}
	return a.jitPipeline
}

// SetJITBackend installs a custom Tier-2 code-generation backend.
func (a *Agent) SetJITBackend(b JITBackend) {
	a.jitBackend = b
}

// JITBackend returns the active Tier-2 backend, initializing the default
// backend lazily (native ARM64 with portable Go fallback on supported !race
// builds; PortableJITBackend otherwise).
func (a *Agent) JITBackend() JITBackend {
	if a.jitBackend == nil {
		a.jitBackend = NewDefaultJITBackend()
	}
	return a.jitBackend
}
