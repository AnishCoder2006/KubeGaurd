package approval

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"github.com/gowebpki/jcs"
)

// Call is one tool call a policy rule sent for approval.
type Call struct {
	Agent           string
	Tool            string
	Arguments       json.RawMessage
	PolicyVersion   string
	ResourceVersion string // target object(s) right now (dryrun.Version: a hash without status); "" if new
}

// IDs returns the call ID, SHA-256 of the RFC 8785 canonical JSON of
// {tool, arguments, agent, policy_version, resource_version}, and the "loose" ID, the same
// without resource_version. Equal loose IDs with different call IDs mean the target changed.
func (c Call) IDs() (callID, looseID string, err error) {
	args := c.Arguments
	if len(args) == 0 {
		args = json.RawMessage("{}")
	}
	base := map[string]any{
		"tool":           c.Tool,
		"arguments":      args,
		"agent":          c.Agent,
		"policy_version": c.PolicyVersion,
	}
	if looseID, err = canonicalHash(base); err != nil {
		return "", "", err
	}
	base["resource_version"] = c.ResourceVersion
	if callID, err = canonicalHash(base); err != nil {
		return "", "", err
	}
	return callID, looseID, nil
}

func canonicalHash(v map[string]any) (string, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	canon, err := jcs.Transform(raw)
	if err != nil {
		return "", fmt.Errorf("canonical json: %w", err)
	}
	sum := sha256.Sum256(canon)
	return hex.EncodeToString(sum[:]), nil
}
