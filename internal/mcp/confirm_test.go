package mcp

import (
	"bufio"
	"os"
	"srv/internal/config"
	"srv/internal/platform"
	"strings"
	"testing"
	"time"
)

type stubPrompter struct {
	called bool
	title  string
	body   string
	allow  bool
	asked  bool
}

func (s *stubPrompter) Confirm(title, body string, _ time.Duration) (bool, bool) {
	s.called = true
	s.title = title
	s.body = body
	return s.allow, s.asked
}

type stubCustomProvider struct {
	name   string
	called bool
	allow  bool
	asked  bool
}

func (s *stubCustomProvider) Name() string { return s.name }
func (s *stubCustomProvider) Confirm(_ *ConfirmContext) (bool, bool) {
	s.called = true
	return s.allow, s.asked
}

func resetConfirmGlobals(t *testing.T) {
	t.Helper()
	prevReader := stdinReader
	prevCap := clientElicitation
	prevSeq := elicitSeq
	prevThresh := elicitAutoCancelThreshold
	prevAuto := elicitAutoCancelled
	prevNow := elicitNow
	prevStdout := os.Stdout
	prevPrompt := platform.Prompt
	prevOSEnabled := osPromptEnabledForTests
	prevExtra := extraConfirmProviders
	t.Cleanup(func() {
		stdinReader = prevReader
		clientElicitation = prevCap
		elicitSeq = prevSeq
		elicitAutoCancelThreshold = prevThresh
		elicitAutoCancelled = prevAuto
		elicitNow = prevNow
		os.Stdout = prevStdout
		platform.Prompt = prevPrompt
		osPromptEnabledForTests = prevOSEnabled
		extraConfirmProviders = prevExtra
	})
}

// TestConfirmChain_InstantAutoCancelTriggersOSFallback simulates a client
// (like Antigravity) that declares elicitation=true in initialize but
// immediately replies action=cancel in <150ms without prompting a human.
// The chain must detect the auto-cancel and fall back to platform.Prompt.
func TestConfirmChain_InstantAutoCancelTriggersOSFallback(t *testing.T) {
	resetConfirmGlobals(t)
	guardActiveForTest(t)

	clientElicitation = true
	elicitSeq = 0
	elicitAutoCancelled = false
	elicitAutoCancelThreshold = 150 * time.Millisecond
	// Simulate 10ms round-trip.
	t0 := time.Date(2026, 11, 28, 22, 0, 0, 0, time.UTC)
	calls := 0
	elicitNow = func() time.Time {
		calls++
		if calls == 1 {
			return t0
		}
		return t0.Add(10 * time.Millisecond)
	}

	reply := `{"jsonrpc":"2.0","id":"srv-elicit-1","result":{"action":"cancel"}}` + "\n"
	stdinReader = bufio.NewReader(strings.NewReader(reply))
	out, err := os.CreateTemp(t.TempDir(), "stdout-*")
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = out
	t.Cleanup(func() { _ = out.Close() })

	stub := &stubPrompter{allow: true, asked: true}
	platform.Prompt = stub
	osPromptEnabledForTests = true

	if r := guardCheckRisky("run", "rm -rf /tmp/x", false); r != nil {
		t.Fatalf("expected OS dialog Allow to proceed, got block: %q", resultText(*r))
	}
	if !stub.called {
		t.Fatal("expected OS dialog fallback to be invoked on instant auto-cancel")
	}
	if !elicitAutoCancelled {
		t.Error("expected elicitAutoCancelled session flag to be set")
	}
}

// TestConfirmChain_InstantAutoCancelOSDenyReturnsGuardDenied verifies
// that clicking Deny in the OS fallback dialog still produces a clean
// guardDenied (human explicitly declined).
func TestConfirmChain_InstantAutoCancelOSDenyReturnsGuardDenied(t *testing.T) {
	resetConfirmGlobals(t)
	guardActiveForTest(t)

	clientElicitation = true
	elicitSeq = 0
	elicitAutoCancelled = false
	elicitAutoCancelThreshold = 150 * time.Millisecond
	t0 := time.Date(2026, 11, 28, 22, 0, 0, 0, time.UTC)
	calls := 0
	elicitNow = func() time.Time {
		calls++
		if calls == 1 {
			return t0
		}
		return t0.Add(5 * time.Millisecond)
	}

	reply := `{"jsonrpc":"2.0","id":"srv-elicit-1","result":{"action":"cancel"}}` + "\n"
	stdinReader = bufio.NewReader(strings.NewReader(reply))
	out, _ := os.CreateTemp(t.TempDir(), "stdout-*")
	os.Stdout = out
	t.Cleanup(func() { _ = out.Close() })

	stub := &stubPrompter{allow: false, asked: true}
	platform.Prompt = stub
	osPromptEnabledForTests = true

	r := guardCheckRisky("run", "rm -rf /tmp/x", false)
	if r == nil {
		t.Fatal("expected guardDenied when user clicks Deny in OS dialog")
	}
	m, _ := r.StructuredContent.(map[string]any)
	if m["denied_by"] != "user" {
		t.Errorf("expected denied_by=user, got %v", m)
	}
}

// TestConfirmChain_RealHumanCancelDoesNotFallback ensures a real human
// clicking Cancel in a working MCP client (Claude Code, elapsed >= 150ms)
// is honoured directly without popping an OS dialog.
func TestConfirmChain_RealHumanCancelDoesNotFallback(t *testing.T) {
	resetConfirmGlobals(t)
	guardActiveForTest(t)

	clientElicitation = true
	elicitSeq = 0
	elicitAutoCancelled = false
	elicitAutoCancelThreshold = 150 * time.Millisecond
	t0 := time.Date(2026, 11, 28, 22, 0, 0, 0, time.UTC)
	calls := 0
	elicitNow = func() time.Time {
		calls++
		if calls == 1 {
			return t0
		}
		return t0.Add(2 * time.Second)
	}

	reply := `{"jsonrpc":"2.0","id":"srv-elicit-1","result":{"action":"cancel"}}` + "\n"
	stdinReader = bufio.NewReader(strings.NewReader(reply))
	out, _ := os.CreateTemp(t.TempDir(), "stdout-*")
	os.Stdout = out
	t.Cleanup(func() { _ = out.Close() })

	stub := &stubPrompter{allow: true, asked: true}
	platform.Prompt = stub
	osPromptEnabledForTests = true

	r := guardCheckRisky("run", "rm -rf /tmp/x", false)
	if r == nil {
		t.Fatal("expected guardDenied on real human cancel")
	}
	if stub.called {
		t.Fatal("OS fallback must NOT fire when human cancelled in working MCP client")
	}
	if elicitAutoCancelled {
		t.Error("elicitAutoCancelled must stay false on real human cancel")
	}
}

// TestConfirmChain_AutoModeDoesNotAffectNonElicitationClients verifies
// that in default "auto" mode, clients that did NOT advertise elicitation
// are completely unaffected (still degrade to guardBlocked unless policy
// is explicitly set to "always").
func TestConfirmChain_AutoModeDoesNotAffectNonElicitationClients(t *testing.T) {
	resetConfirmGlobals(t)
	guardActiveForTest(t)

	clientElicitation = false
	elicitAutoCancelled = false
	stdinReader = nil

	stub := &stubPrompter{allow: true, asked: true}
	platform.Prompt = stub
	osPromptEnabledForTests = true

	// Default "auto" mode: must NOT pop OS dialog when client omitted elicitation.
	r := guardCheckRisky("run", "rm -rf /tmp/x", false)
	if r == nil {
		t.Fatal("auto mode with elicitation=false must hard-deny (guardBlocked)")
	}
	if stub.called {
		t.Fatal("auto mode must not pop OS dialog when client never advertised elicitation")
	}
	if !strings.Contains(resultText(*r), "confirm=true") {
		t.Errorf("expected guardBlocked message, got %q", resultText(*r))
	}

	// Opt-in "always" mode: OS dialog fires even when elicitation=false.
	SetGuardConfigForTests(&config.Config{
		Guard: &config.GuardConfig{ConfirmFallback: "always"},
	})
	if r2 := guardCheckRisky("run", "rm -rf /tmp/x", false); r2 != nil {
		t.Fatalf("always mode with OS Allow should proceed, got %q", resultText(*r2))
	}
	if !stub.called {
		t.Fatal("expected OS dialog to run in always mode")
	}
}

// TestConfirmChain_OffModeDisablesOSFallback ensures confirm_fallback=off
// disables OS dialogs even on auto-cancel, degrading to guardBlocked.
func TestConfirmChain_OffModeDisablesOSFallback(t *testing.T) {
	resetConfirmGlobals(t)
	guardActiveForTest(t)
	SetGuardConfigForTests(&config.Config{
		Guard: &config.GuardConfig{ConfirmFallback: "off"},
	})

	clientElicitation = true
	elicitAutoCancelled = true // already detected earlier in session
	stdinReader = bufio.NewReader(strings.NewReader(""))

	stub := &stubPrompter{allow: true, asked: true}
	platform.Prompt = stub
	osPromptEnabledForTests = true

	r := guardCheckRisky("run", "rm -rf /tmp/x", false)
	if r == nil {
		t.Fatal("off mode must degrade to guardBlocked")
	}
	if stub.called {
		t.Fatal("off mode must not invoke OS dialog")
	}
	if !strings.Contains(resultText(*r), "confirm=true") {
		t.Errorf("expected guardBlocked message, got %q", resultText(*r))
	}
}

// TestConfirmChain_CustomExtensionProvider verifies RegisterConfirmProvider
// extends the fallback chain cleanly without modifying built-in providers.
func TestConfirmChain_CustomExtensionProvider(t *testing.T) {
	resetConfirmGlobals(t)
	guardActiveForTest(t)

	clientElicitation = false
	elicitAutoCancelled = false
	stdinReader = nil

	custom := &stubCustomProvider{name: "custom-ext", allow: true, asked: true}
	RegisterConfirmProvider(custom)

	if r := guardCheckRisky("run", "rm -rf /tmp/x", false); r != nil {
		t.Fatalf("expected custom provider Allow to proceed, got %q", resultText(*r))
	}
	if !custom.called {
		t.Fatal("expected registered custom provider to be called")
	}
}
