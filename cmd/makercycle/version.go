package main

import (
	"runtime/debug"
	"strings"
)

// defaultVersion é o valor de Version num build sem versão injetada.
const defaultVersion = "0.1.0"

// modulePath é o módulo que `go install github.com/operafex/makercycle/cmd/makercycle@vX.Y.Z` baixa.
const modulePath = "github.com/operafex/makercycle"

// Version define a versão atual do makercycle seguindo SemVer.
// É uma variável (e não constante) para ser injetada no build por `-ldflags "-X main.Version=..."`.
var Version = defaultVersion

// readBuildInfo existe para os testes simularem o que o toolchain grava no binário.
var readBuildInfo = debug.ReadBuildInfo

// GetVersion retorna o nome da aplicação concatenado com o prefixo 'v' e a versão.
// Espaços são removidos e um único 'v' inicial é descartado, pois a tag do release já chega como "vX.Y.Z".
// Sem -ldflags, a versão do módulo gravada pelo `go install ...@vX.Y.Z` substitui o valor padrão.
func GetVersion() string {
	v := Version
	if strings.TrimSpace(v) == defaultVersion {
		if bv, ok := installedModuleVersion(); ok {
			v = bv
		}
	}
	return "makercycle v" + strings.TrimPrefix(strings.TrimSpace(v), "v")
}

// installedModuleVersion devolve a versão do módulo quando o binário veio de `go install pkg@versão`.
// Builds locais (`go build` na árvore do código) têm Main.Sum vazio e versão "(devel)" ou pseudo-versão
// do controle de versão; nesses casos o valor padrão continua valendo.
func installedModuleVersion() (string, bool) {
	bi, ok := readBuildInfo()
	if !ok || bi.Main.Path != modulePath || bi.Main.Sum == "" || !strings.HasPrefix(bi.Main.Version, "v") {
		return "", false
	}
	return bi.Main.Version, true
}
