.PHONY: help fmt fmt-check vet test build install check clean

help: ## Lista os alvos
	@grep -E '^[a-z-]+:.*##' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-10s %s\n", $$1, $$2}'

fmt: ## Formata o código (gofmt -w)
	gofmt -w .

fmt-check: ## Falha se algum arquivo não estiver formatado
	@out="$$(gofmt -l .)"; if [ -n "$$out" ]; then echo "Arquivos sem gofmt:"; echo "$$out"; exit 1; fi

vet: ## go vet
	go vet ./...

test: ## Testes com detector de corrida
	go test -race ./...

build: ## Compila ./makercycle
	go build -o makercycle ./cmd/makercycle

install: ## Instala no GOBIN
	go install ./cmd/makercycle

check: fmt-check vet test ## O mesmo que o CI roda

clean: ## Remove o binário local
	rm -f makercycle
