package cycle

import "errors"

// Worktree sem entrega: o chamador roda o ciclo em WorkDir com outro processo, lê o patch e descarta.

// Open cria e semeia o worktree sem mudar o diretório do processo. Os mapas do orquestrador não são
// copiados; skip são caminhos relativos a MainDir que ficam de fora da semente.
func (s *WorktreeSession) Open(refs []string, skip ...string) (out []string, err error) {
	if err := s.add(); err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			s.BaseTree = ""
			err = errors.Join(err, s.remove())
		}
	}()
	if err := s.seed(skip...); err != nil {
		return nil, err
	}
	if err := s.makeDirs(); err != nil {
		return nil, err
	}
	if out, err = s.adoptReferences(refs); err != nil {
		return nil, err
	}
	if s.BaseTree, err = s.snapshot(); err != nil {
		return nil, err
	}
	return out, nil
}

// Patch é a diferença entre o ponto de partida e o estado atual, sem os artefatos da execução.
func (s *WorktreeSession) Patch() ([]byte, error) { return s.patch() }

// Discard remove o worktree sem preservar nem aplicar nada.
func (s *WorktreeSession) Discard() error { return s.remove() }
