package main

import (
	"context"
	"fmt"
	"log"
	"os/exec"
	"strings"

	"github.com/lichdotdev/lich/extension"
)

const onCloseDone extension.Handler = "closeDone"

// encerrarConcluidos asks the flow's Encerrados command which of the board's
// cards are done at the source, and takes each one off: its sessions closed,
// its worktree and local branch deleted. A card whose worktree holds work no
// remote has stays, with the reason on it.
func (a *app) encerrarConcluidos(ctx context.Context) {
	e := a.esteira()
	if e == nil || e.Encerrados == "" {
		a.erro = a.t("closeDone.noCommand")
		return
	}
	var ids []string
	for _, c := range a.cartoes {
		if c.Projeto == e.Projeto {
			ids = append(ids, shellQuote(c.ID))
		}
	}
	if len(ids) == 0 {
		return
	}
	out, err := comando(ctx, a.ambiente(e), e.Encerrados+" "+strings.Join(ids, " ")).Output()
	if err != nil {
		a.erro = fmt.Sprintf("%s: %v", e.Projeto, err)
		return
	}
	feitos := map[string]bool{}
	for _, id := range strings.Fields(string(out)) {
		feitos[id] = true
	}
	sessoes, err := a.conn.Sessions(ctx)
	if err != nil {
		a.erro = err.Error()
		return
	}
	restam := a.cartoes[:0]
	for _, c := range a.cartoes {
		if c.Projeto != e.Projeto || !feitos[c.ID] {
			restam = append(restam, c)
			continue
		}
		if motivo := a.apagarWorktree(ctx, c, sessoes); motivo != "" {
			c.Aguardando, c.Motivo = true, motivo
			restam = append(restam, c)
		}
	}
	a.cartoes = restam
}

// apagarWorktree removes the card's worktree and local branch, or says why
// it would lose work by doing so.
func (a *app) apagarWorktree(ctx context.Context, c *cartao, sessoes []extension.Session) string {
	if c.Path == "" {
		return ""
	}
	git := func(args ...string) (string, error) {
		out, err := exec.CommandContext(ctx, "git", append([]string{"-C", c.Path}, args...)...).CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
	sujo, err := git("status", "--porcelain")
	if err != nil {
		return err.Error()
	}
	if sujo != "" {
		return a.t("closeDone.dirty")
	}
	soLocal, err := git("log", "--oneline", "HEAD", "--not", "--remotes")
	if err != nil {
		return err.Error()
	}
	if soLocal != "" {
		return a.t("closeDone.unpushed")
	}
	branch, err := git("branch", "--show-current")
	if err != nil {
		return err.Error()
	}
	comum, err := git("rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return err.Error()
	}
	fechadas, motivo := fecharSessoes(ctx, c, sessoes, "remove")
	if motivo != "" {
		return motivo
	}
	if fechadas == 0 {
		if out, err := exec.CommandContext(ctx, "git", "--git-dir", comum, "worktree", "remove", c.Path).CombinedOutput(); err != nil {
			return strings.TrimSpace(string(out))
		}
	}
	if branch != "" {
		// -D: a squash merge leaves the branch's commits out of main, so -d
		// would refuse a branch that is already in.
		if out, err := exec.CommandContext(ctx, "git", "--git-dir", comum, "branch", "-D", branch).CombinedOutput(); err != nil {
			log.Printf("branch -D %s: %v %s", branch, err, out)
		}
	}
	return ""
}

// fecharSessoes closes the card's sessions through lich's CLI, which keeps
// the window in step with the disk; worktree, keep or remove, is what lich
// does with the checkout as the last one closes. It returns how many it
// closed, or why it stopped.
func fecharSessoes(ctx context.Context, c *cartao, sessoes []extension.Session, worktree string) (int, string) {
	var abertas []string
	for _, s := range sessoes {
		if s.Project == c.Projeto && s.Path == c.Path {
			abertas = append(abertas, s.ID)
		}
	}
	for i, id := range abertas {
		args := []string{"close", "--project", c.Projeto}
		if i == len(abertas)-1 {
			args = append(args, "--worktree", worktree)
		}
		if out, err := exec.CommandContext(ctx, "lich", append(args, id)...).CombinedOutput(); err != nil {
			return i, strings.TrimSpace(string(out))
		}
	}
	return len(abertas), ""
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
