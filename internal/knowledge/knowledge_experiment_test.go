package knowledge

import (
	"reflect"
	"testing"
)

// KE-H2: gabarito separado em código e documentação (.md).
func TestSplitExpectedFiles(t *testing.T) {
	code, docs := splitExpectedFiles([]string{"app/a.rb", "docs/x.md", "README.MD", "./b.go", "app/a.rb", ""})
	if !reflect.DeepEqual(code, []string{"app/a.rb", "b.go"}) || !reflect.DeepEqual(docs, []string{"docs/x.md", "README.MD"}) {
		t.Errorf("splitExpectedFiles = %q / %q", code, docs)
	}
}

// KE-H5: artefatos do registro incluem o mapa de conhecimento e o sumário de falhas.
func TestExperimentArtifactsIncludeKnowledge(t *testing.T) {
	a := ExperimentArtifacts("run.log")
	if a["KNOWLEDGE_IMPACT.md"] != ".makercycle/state/KNOWLEDGE_IMPACT.md" || a["RECENT_FAILURES.md"] != ".makercycle/state/RECENT_FAILURES.md" {
		t.Errorf("experimentArtifacts = %v", a)
	}
	if a["IMPACT.md"] != ImpactReportPath || a["execucao.log"] != "run.log" {
		t.Errorf("artefatos do PRD 2 preservados: %v", a)
	}
}
