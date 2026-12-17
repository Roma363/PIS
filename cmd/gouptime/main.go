// Command gouptime — точка входу сервісу GoUptime.
//
// Цільова послідовність (PLAN.md §3.2, Ітерація 2.5, TASK-019/TASK-030):
// logger → Fail-Fast config.LoadFile → scheduler → очікування SIGINT/SIGTERM →
// скасування контексту → scheduler.Wait() → закриття лог-файлу.
//
// TDD RED stub: точка входу реалізується в Ітерації 2.5 після відповідного TEST-GATE.
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "gouptime: not implemented yet (TDD RED stage)")
	os.Exit(1)
}
