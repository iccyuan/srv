package mcp

import (
	"srv/internal/mcplog"
	"srv/internal/platform"
	"testing"
	"time"
)

// ConfirmContext carries the prompt text plus outcome signals from
// earlier providers in the confirmation chain so fallback extensions
// can decide cleanly whether they apply.
type ConfirmContext struct {
	Prompt           string
	MCPAttempted     bool
	MCPAutoCancelled bool
	MCPError         bool
}

// ConfirmProvider is the extensible confirmation seam for guard and
// sudo human-in-the-loop prompts. Returning asked=true ends the chain
// (either allow=true to proceed or allow=false for an explicit human
// denial). Returning asked=false means this provider could not reach a
// human and the chain should try the next provider.
type ConfirmProvider interface {
	Name() string
	Confirm(ctx *ConfirmContext) (allow bool, asked bool)
}

// osPromptTimeout bounds the OS confirmation dialog below the standard
// 60s MCP per-tool timeout so an unattended session degrades cleanly
// instead of hanging the stdio loop.
const osPromptTimeout = 55 * time.Second

// osPromptEnabledForTests lets unit tests opt into osDialogConfirmProvider
// with a stubbed platform.Prompt; default false keeps unrelated unit
// tests from ever popping a real GUI dialog during `go test ./...`.
var osPromptEnabledForTests bool

// extraConfirmProviders holds optional extension providers registered
// via RegisterConfirmProvider. They run after the built-in providers
// only when earlier providers returned asked=false.
var extraConfirmProviders []ConfirmProvider

// RegisterConfirmProvider appends a custom fallback ConfirmProvider to
// the confirmation chain without modifying built-in MCP elicitation or
// other AI clients' behaviour.
func RegisterConfirmProvider(p ConfirmProvider) {
	if p == nil {
		return
	}
	extraConfirmProviders = append(extraConfirmProviders, p)
}

type mcpElicitationProvider struct{}

func (mcpElicitationProvider) Name() string { return "mcp-elicitation" }

func (mcpElicitationProvider) Confirm(ctx *ConfirmContext) (bool, bool) {
	return elicitConfirmViaMCP(ctx)
}

// osDialogConfirmProvider is the built-in fallback extension that
// surfaces a native OS Allow/Deny dialog via platform.Prompt when the
// MCP client could not prompt the human itself.
//
// Policy (`config.GuardConfirmFallback()` / SRV_GUARD_CONFIRM_FALLBACK):
//   - "auto" (default): activates ONLY when MCP elicitation failed or
//     auto-cancelled without prompting (e.g. clients that advertise
//     elicitation capability but immediately reply action=cancel).
//     Clients with working MCP elicitation (Claude Code) and clients
//     that intentionally omitted elicitation are completely untouched.
//   - "always": activates whenever MCP elicitation returned asked=false
//     (including clients without elicitation capability).
//   - "off": disabled; degrades straight to guardBlocked.
type osDialogConfirmProvider struct{}

func (osDialogConfirmProvider) Name() string { return "os-dialog" }

func (osDialogConfirmProvider) Confirm(ctx *ConfirmContext) (bool, bool) {
	if testing.Testing() && !osPromptEnabledForTests {
		return false, false
	}
	if platform.Prompt == nil {
		return false, false
	}
	mode := loadGuardConfig().GuardConfirmFallback()
	switch mode {
	case "off":
		return false, false
	case "auto":
		if !ctx.MCPAutoCancelled && !ctx.MCPError {
			return false, false
		}
	case "always":
		// Always eligible when primary MCP elicitation didn't ask.
	default:
		return false, false
	}
	allow, asked := platform.Prompt.Confirm("srv guard confirmation", ctx.Prompt, osPromptTimeout)
	mcplog.Logf("confirm provider=%s allow=%v asked=%v", "os-dialog", allow, asked)
	return allow, asked
}

// runConfirmChain walks the confirmation providers in priority order:
//  1. MCP elicitation (native client UI -- Claude Code etc. stop here)
//  2. OS-native confirmation dialog fallback (gated by fallback policy)
//  3. Any custom extension providers registered via RegisterConfirmProvider
func runConfirmChain(prompt string) (allow bool, asked bool) {
	ctx := &ConfirmContext{Prompt: prompt}
	providers := make([]ConfirmProvider, 0, 2+len(extraConfirmProviders))
	providers = append(providers, mcpElicitationProvider{}, osDialogConfirmProvider{})
	providers = append(providers, extraConfirmProviders...)
	for _, p := range providers {
		if a, ok := p.Confirm(ctx); ok {
			return a, true
		}
	}
	return false, false
}
