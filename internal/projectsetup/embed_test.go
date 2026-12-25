package projectsetup

import (
	"testing"
)

// EM-H4: embeddedAgentsDir é o caminho dentro do FS embutido.
func TestEmbeddedAgentsDirConstant(t *testing.T) {
	if EmbeddedAgentsDir != ".makercycle/agents" {
		t.Errorf("embeddedAgentsDir = %q; want %q", EmbeddedAgentsDir, ".makercycle/agents")
	}
}
