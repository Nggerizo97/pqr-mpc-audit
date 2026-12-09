package bootstrap

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
)

// amplifyPlaceholder is what Amplify writes into env vars backed by secret().
const amplifyPlaceholder = "<value will be resolved during runtime>"

// ResolveAmplifySecrets fetches Amplify Gen 2 secret() values for custom (Go)
// functions. Amplify only sets a placeholder plus AMPLIFY_SSM_ENV_CONFIG
// ({"ENV":{"path":...,"sharedPath":...}}); Node functions resolve it with a
// shim, Go functions must do it themselves. Branch values win over shared ones.
func ResolveAmplifySecrets(ctx context.Context, client *ssm.Client) error {
	raw := os.Getenv("AMPLIFY_SSM_ENV_CONFIG")
	if raw == "" || raw == "{}" {
		return nil
	}
	var cfg map[string]struct {
		Path       string `json:"path"`
		SharedPath string `json:"sharedPath"`
	}
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return fmt.Errorf("AMPLIFY_SSM_ENV_CONFIG: %w", err)
	}
	var names []string
	for _, c := range cfg {
		names = append(names, c.Path, c.SharedPath)
	}
	values := map[string]string{}
	for i := 0; i < len(names); i += 10 { // GetParameters accepts 10 names per call
		out, err := client.GetParameters(ctx, &ssm.GetParametersInput{Names: names[i:min(i+10, len(names))], WithDecryption: aws.Bool(true)})
		if err != nil {
			return fmt.Errorf("ssm GetParameters: %w", err)
		}
		for _, p := range out.Parameters {
			values[aws.ToString(p.Name)] = aws.ToString(p.Value)
		}
	}
	for env, c := range cfg {
		if v, ok := values[c.Path]; ok {
			os.Setenv(env, v)
		} else if v, ok := values[c.SharedPath]; ok {
			os.Setenv(env, v)
		} else if os.Getenv(env) == amplifyPlaceholder {
			os.Unsetenv(env)
			log.Printf("secret %s is not set (npx ampx sandbox secret set %s)", env, env)
		}
	}
	return nil
}

// LocalSecret returns env var k, or a value persisted under dataDir/.secrets,
// generating one on first run. Local development only.
func LocalSecret(dataDir, k string, gen func() string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	p := filepath.Join(dataDir, ".secrets", strings.ToLower(k))
	if b, err := os.ReadFile(p); err == nil && len(strings.TrimSpace(string(b))) > 0 {
		return strings.TrimSpace(string(b))
	}
	v := gen()
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	if err := os.WriteFile(p, []byte(v), 0o600); err == nil {
		log.Printf("generated local %s in %s (set it in .env.local to pin it)", k, p)
	}
	return v
}
