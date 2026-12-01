// keygen makes an agent key and the hash that goes in policies/agents.yaml.
//
//	go run ./cmd/keygen
//
// Give the key to the agent (e.g. KUBEGUARD_AGENT_KEY in .env); put only the hash in agents.yaml.
package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

func main() {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	key := hex.EncodeToString(b)
	sum := sha256.Sum256([]byte(key))
	fmt.Printf("key:        %s\nkey_sha256: %s\n", key, hex.EncodeToString(sum[:]))
}
