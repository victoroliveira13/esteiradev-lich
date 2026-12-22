# Esteira

Extensão do [lich](https://github.com/lichdotdev/lich) para orquestrar demandas por etapas. A lateral lista as
demandas que um comando devolve; **iniciar** abre uma worktree e uma sessão para a demanda, e o quadro manda a essa
sessão o prompt de cada etapa, em ordem. A sessão encerra a etapa gravando `concluido` no arquivo `.esteira` da
worktree; sem isso, o card fica marcado como aguardando você. Arrastar o card entre colunas força a etapa.

## Instalar

Requisitos: lich 0.95 ou mais novo, `sh`, `curl` e `jq` (Linux ou macOS). O `gh` logado é opcional: mostra o PR dos
cards no fim da esteira.

No lich, em Configurações › Extensões, instale a Esteira pelo catálogo, ou por **Instalar de…** com
`https://github.com/victoroliveira13/esteiradev-lich`.

Para desenvolver, com Go (a versão do `go.mod`):

```sh
git clone https://github.com/victoroliveira13/esteiradev-lich.git ~/dev/esteira
cd ~/dev/esteira
go build -o esteira .
lich extension check .          # confere a pasta como uma instalação conferiria
mkdir -p ~/.config/lich/extensions
ln -s "$PWD" ~/.config/lich/extensions/esteira
```

Reinicie o lich. A Esteira aparece como uma superfície nova (ícone de kanban); sem configuração, o quadro abre
**Projetos**.

Para atualizar: `git pull`, `go build -o esteira .` e reinicie o lich (ou encerre o processo `esteira`, que o lich
sobe de novo).

## Configurar

A engrenagem do cabeçalho abre **Projetos**: na primeira vez, a URL do YouTrack e um token permanente; depois, uma
linha por projeto aberto no lich, com o projeto do YouTrack de onde vêm as demandas dele e a esteira de onde copiar as
etapas. Os campos da fila (estado, a fazer, concluído, responsável, grupo, destaque) vêm do projeto do YouTrack, já
escolhidos; o ícone de ajustes da linha troca o agrupamento e o destaque. O token fica em `segredos.json` (permissão
0600), fora do `config.json`; sem ele, os scripts usam o `YOUTRACK_TOKEN` do ambiente do lich. Com mais de uma esteira,
o cabeçalho mostra uma aba por projeto; marque **Todos os projetos numa tela só** em Projetos
(`"umaTela": true` no `config.json`) para um quadro só: cada coluna junta a mesma etapa de todos os projetos, a fila de
todos fica na lateral e o lápis da coluna pergunta de qual projeto é a etapa a editar. Com o quadro único, **Esconder projetos sem
demandas** (`"ocultarVazios": true`) tira da lateral o projeto sem nada a fazer e sem arquivados. Requer `sh`, `curl` e `jq` (Linux e macOS).

A tela grava o `config.json` no diretório de dados da extensão (`~/.config/lich/extension-data/esteira/`), que também
se edita à mão. Exemplo com o YouTrack:

```json
{
  "esteiras": [
    {
      "projeto": "meu-projeto",
      "fonte": "~/dev/esteira/exemplos/youtrack.sh https://youtrack.exemplo.com 'project: ABC State: Open has: -Assignee' Sprint Type",
      "grupos": "~/dev/esteira/exemplos/youtrack-sprints.sh https://youtrack.exemplo.com 0-1",
      "detalhe": "~/dev/esteira/exemplos/youtrack-detalhe.sh https://youtrack.exemplo.com",
      "encerrados": "~/dev/esteira/exemplos/youtrack-encerrados.sh https://youtrack.exemplo.com State Done",
      "origem": "YouTrack",
      "worktree": "{tipo}/{id}",
      "etapas": [
        { "papel": "Planejador", "prompt": "Planeje o card {id} ({titulo}) ..." },
        { "papel": "Desenvolvedor", "prompt": "..." },
        { "papel": "QA", "limite": 1, "revisao": true, "prompt": "..." }
      ]
    }
  ]
}
```

- `projeto`: nome do projeto no lich.
- `fonte`: roda em `sh -c` e imprime `[{"id", "titulo", "grupo", "destaque", "pai"}]`. `exemplos/youtrack.sh` lê uma
  busca do YouTrack: `grupo` é o campo dado (a sprint), `destaque` marca as issues em que o campo do 4º argumento
  (padrão `Type`) vale o 5º (padrão `Bug`), que passam na frente da fila de cada etapa, e `pai` é o EPIC, pelo link do
  6º argumento (padrão `Subtask`) a uma issue do mesmo projeto, que agrupa os filhos na lateral.
- `grupos` (opcional): imprime `[{"nome", "periodo"}]`, as opções do menu de grupos da lateral na ordem dada. Sem ele,
  o menu mostra os grupos das demandas.
- `detalhe` (opcional): mostra o card na tela da Esteira; `origem` nomeia o botão que abre a demanda na fonte.
- `encerrados` (opcional): recebe os ids do quadro e imprime os concluídos na fonte, para o botão que tira esses cards
  da esteira.
- `respostas` (opcional): recebe `<id>@<ms>` dos cards arquivados numa pergunta (a etapa gravou `perguntado <resumo>`
  no `.esteira` depois de publicar a pergunta no card) e imprime os que ganharam comentário de outra pessoa desde então.
  Na lateral, o arquivado tem uma barra vermelha enquanto espera e verde quando respondido; ao voltar para a esteira,
  a etapa recebe o aviso para ler os comentários novos. `exemplos/youtrack-respostas.sh` faz isso no YouTrack.
- `worktree` e `prompt` aceitam `{id}`, `{titulo}` e `{tipo}` (`fix` para o card destacado, que é bug; `feat` para os outros).
- `papel`: o agente da etapa. As instruções e a memória dele ficam em `papeis/<projeto>/<papel>/` no mesmo diretório,
  uma cópia por projeto, e se editam pelo lápis no cabeçalho da coluna. A esteira copiada de outra em **Projetos** nasce
  com os papéis dela.
- `limite`: quantos cards a etapa roda ao mesmo tempo; os demais esperam a vez. Sem limite, `0`.
- `revisao`: a etapa só conclui depois que você aprova o rascunho dela no quadro. `liberar`: a etapa só começa quando
  você libera o card (para o que age fora da máquina: commit, push, PR).
- `bloqueados` (opcional): um comando como o `encerrados`, que recebe os ids dos cards concluídos e imprime os bloqueados na fonte (o mesmo `youtrack-encerrados.sh` com `Fila BLOCKED`, por exemplo). O card bloqueado fica vermelho e aparece em "Esperam você".
- `base` (opcional): a branch do remoto de onde nasce a worktree de um card novo, por exemplo `main`. A esteira faz `git fetch <remoto> <base>` e cria a branch do card em `<remoto>/<base>`; uma branch que já existe fica como está. Sem `base`, a worktree nasce da branch em que o projeto está. `remoto` (opcional) nomeia o remoto, `origin` sem ele.
- `nomeGrupo` e `nomeDestaque` (opcionais): como a lateral chama um grupo e a seção das demandas em destaque, `"sprint"` e `"Bugs"` por exemplo. Sem eles, "grupo" e "Em destaque".
- `iniciarDestaque` (opcional, `true`/`false`): inicia sozinho, a cada atualização da fila, as demandas em destaque (os bugs, na fonte do YouTrack) que não estão no quadro, arquivadas nem ocultas, e nunca uma que você tirou da esteira. Respeita o `limite` de cada etapa. Liga e desliga por projeto no ícone de ajustes da linha dele em Projetos.
- `tratarRevisao` e `ghUsuario` (opcionais): o papel que recebe as threads abertas do PR, e a conta do `gh` a usar.

Os scripts do YouTrack leem o token de `YOUTRACK_TOKEN`, que precisa estar no ambiente em que o lich roda.

O estado dos cards fica em `state.json`, os arquivados em `arquivados.json` e os ocultos em `ocultos.json`, no mesmo
diretório.

## Desenvolver

```sh
go vet ./... && go test ./...
go build -o esteira .
```

Depois de cada build, reinicie o lich ou encerre o processo `esteira`. `./release.sh vX.Y.Z` monta os pacotes de
release em `dist/`; um tag `v*` publica pelo GitHub Actions.
