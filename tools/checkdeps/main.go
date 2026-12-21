// Command checkdeps проверяет правило импортов между модулями.
//
// Модуль internal/<name> может импортировать только contracts, platform
// и свои подпакеты. Нарушение значит, что граница модуля протекла.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
)

const internalPrefix = "mail2one/internal/"

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "checkdeps:", err)
		os.Exit(1)
	}
}

func run() error {
	cmd := exec.Command("go", "list", "-f", `{{.ImportPath}}|{{join .Imports " "}}`, "./internal/...")
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("go list: %w", err)
	}

	violations := 0
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		pkg, imports, ok := strings.Cut(line, "|")
		if !ok {
			continue
		}
		mod := moduleOf(pkg)
		if mod == "" || mod == "contracts" || mod == "platform" {
			continue
		}
		for _, imp := range strings.Fields(imports) {
			if !strings.HasPrefix(imp, internalPrefix) || allowed(imp, mod) {
				continue
			}
			fmt.Printf("нарушение: %s импортирует %s\n", pkg, imp)
			violations++
		}
	}
	if violations > 0 {
		return fmt.Errorf("найдено нарушений: %d", violations)
	}
	fmt.Println("checkdeps: границы модулей в порядке")
	return nil
}

// moduleOf отдаёт имя модуля из пути пакета.
func moduleOf(pkg string) string {
	rest, ok := strings.CutPrefix(pkg, internalPrefix)
	if !ok {
		return ""
	}
	mod, _, _ := strings.Cut(rest, "/")
	return mod
}

// allowed разрешает общие слои, свои подпакеты и явные исключения по слоям.
//
// contracts и platform — общие для всех. store, messages и security — нижние
// библиотечные слои: их видит ядро. api стоит над ядром и видит его и security.
// Всё остальное — только свои подпакеты. Матрица описана в docs/MODULES.md.
func allowed(imp, mod string) bool {
	for _, shared := range []string{internalPrefix + "contracts", internalPrefix + "platform"} {
		if imp == shared || strings.HasPrefix(imp, shared+"/") {
			return true
		}
	}
	if imp == internalPrefix+mod || strings.HasPrefix(imp, internalPrefix+mod+"/") {
		return true
	}
	for _, lower := range extraLayers[mod] {
		full := internalPrefix + lower
		if imp == full || strings.HasPrefix(imp, full+"/") {
			return true
		}
	}
	return false
}

// extraLayers исключения из плоского запрета, по одному на слой.
var extraLayers = map[string][]string{
	"core":  {"store", "messages", "security", "files", "plugins"},
	"api":   {"core", "security", "themes", "files"},
	"files": {"store", "plugins"},
}
