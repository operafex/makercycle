package main

import (
	"regexp"
	"runtime/debug"
	"testing"
)

// V-H1: a constante Version deve ser exatamente "0.1.0".
func TestVersionConstantValue(t *testing.T) {
	if Version != "0.1.0" {
		t.Errorf("Version = %q; want %q", Version, "0.1.0")
	}
}

// V-H2: GetVersion deve retornar exatamente "makercycle v0.1.0".
func TestGetVersionReturnsPrefixedVersion(t *testing.T) {
	want := "makercycle v0.1.0"
	if got := GetVersion(); got != want {
		t.Errorf("GetVersion() = %q; want %q", got, want)
	}
}

// V-E1: GetVersion deve ser derivado da constante Version (sem duplicar a string).
func TestGetVersionIsDerivedFromVersionConstant(t *testing.T) {
	want := "makercycle v" + Version
	if got := GetVersion(); got != want {
		t.Errorf("GetVersion() = %q; want %q", got, want)
	}
}

// V-E2: Version deve estar no formato SemVer MAJOR.MINOR.PATCH.
func TestVersionIsSemver(t *testing.T) {
	semver := regexp.MustCompile(`^\d+\.\d+\.\d+$`)
	if !semver.MatchString(Version) {
		t.Errorf("Version = %q; want formato MAJOR.MINOR.PATCH", Version)
	}
}

// V-E3: GetVersion deve obedecer estritamente ao formato "makercycle vX.Y.Z",
// sem espaços nas bordas, quebra de linha, "v" duplicado ou sufixo extra.
func TestGetVersionStrictFormat(t *testing.T) {
	format := regexp.MustCompile(`^makercycle v\d+\.\d+\.\d+$`)
	if got := GetVersion(); !format.MatchString(got) {
		t.Errorf("GetVersion() = %q; want formato %q", got, "makercycle vX.Y.Z")
	}
}

// V-E4: GetVersion deve ser determinística (mesma saída em chamadas sucessivas).
func TestGetVersionIsDeterministic(t *testing.T) {
	first := GetVersion()
	for i := 0; i < 3; i++ {
		if got := GetVersion(); got != first {
			t.Errorf("chamada %d: GetVersion() = %q; want %q", i+2, got, first)
		}
	}
}

// VR-H1: Version precisa ser variável (o linker só injeta -X em var string).
func TestVersionIsInjectableVar(t *testing.T) {
	orig := Version
	t.Cleanup(func() { Version = orig })
	Version = "9.9.9"
	if got := GetVersion(); got != "makercycle v9.9.9" {
		t.Errorf("GetVersion() = %q; want %q", got, "makercycle v9.9.9")
	}
}

// VR-H2: tag do GitHub ("v1.2.3") injetada em Version não duplica o "v".
func TestGetVersionStripsLeadingV(t *testing.T) {
	orig := Version
	t.Cleanup(func() { Version = orig })
	cases := map[string]string{
		"v1.2.3":      "makercycle v1.2.3",
		"1.2.3":       "makercycle v1.2.3",
		"v2.0.0-rc.1": "makercycle v2.0.0-rc.1",
		" v1.0.0\n":   "makercycle v1.0.0",
	}
	for in, want := range cases {
		Version = in
		if got := GetVersion(); got != want {
			t.Errorf("Version=%q: GetVersion() = %q; want %q", in, got, want)
		}
	}
}

// VB-H1: instalado por `go install ...@v1.2.3` (sem -ldflags), a versão vem do módulo gravado no binário.
func TestGetVersionFallsBackToInstalledModuleVersion(t *testing.T) {
	origInfo, origVersion := readBuildInfo, Version
	t.Cleanup(func() { readBuildInfo, Version = origInfo, origVersion })
	readBuildInfo = func() (*debug.BuildInfo, bool) {
		return &debug.BuildInfo{Main: debug.Module{Path: modulePath, Version: "v1.2.3", Sum: "h1:abc"}}, true
	}
	if got := GetVersion(); got != "makercycle v1.2.3" {
		t.Errorf("GetVersion() = %q; want %q", got, "makercycle v1.2.3")
	}
}

// VB-E1: -ldflags tem prioridade sobre a versão do módulo.
func TestGetVersionLdflagsBeatBuildInfo(t *testing.T) {
	origInfo, origVersion := readBuildInfo, Version
	t.Cleanup(func() { readBuildInfo, Version = origInfo, origVersion })
	readBuildInfo = func() (*debug.BuildInfo, bool) {
		return &debug.BuildInfo{Main: debug.Module{Path: modulePath, Version: "v1.2.3", Sum: "h1:abc"}}, true
	}
	Version = "v2.0.0"
	if got := GetVersion(); got != "makercycle v2.0.0" {
		t.Errorf("GetVersion() = %q; want %q", got, "makercycle v2.0.0")
	}
}

// VB-E2: builds locais ((devel), pseudo-versão sem Sum, outro módulo ou sem build info) mantêm a versão padrão.
func TestGetVersionIgnoresNonInstalledBuildInfo(t *testing.T) {
	origInfo, origVersion := readBuildInfo, Version
	t.Cleanup(func() { readBuildInfo, Version = origInfo, origVersion })
	cases := map[string]func() (*debug.BuildInfo, bool){
		"devel": func() (*debug.BuildInfo, bool) {
			return &debug.BuildInfo{Main: debug.Module{Path: modulePath, Version: "(devel)"}}, true
		},
		"sem Sum": func() (*debug.BuildInfo, bool) {
			return &debug.BuildInfo{Main: debug.Module{Path: modulePath, Version: "v0.0.0-2026-abc+dirty"}}, true
		},
		"outro módulo": func() (*debug.BuildInfo, bool) {
			return &debug.BuildInfo{Main: debug.Module{Path: "example.com/x", Version: "v1.0.0", Sum: "h1:x"}}, true
		},
		"sem info": func() (*debug.BuildInfo, bool) { return nil, false },
	}
	for name, fn := range cases {
		readBuildInfo = fn
		if got := GetVersion(); got != "makercycle v"+defaultVersion {
			t.Errorf("%s: GetVersion() = %q; want a versão padrão", name, got)
		}
	}
}
