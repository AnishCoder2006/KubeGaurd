// auditverify checks a KubeGuard audit log: go run ./cmd/auditverify audit.jsonl
package main

import (
	"fmt"
	"os"

	"github.com/AnishCoder2006/kubeguard/gateway/internal/audit"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: auditverify <audit.jsonl>")
		os.Exit(2)
	}
	n, err := audit.Verify(os.Args[1])
	if err != nil {
		fmt.Println("BROKEN:", err)
		os.Exit(1)
	}
	fmt.Printf("OK: %d lines, chain intact\n", n)
}
