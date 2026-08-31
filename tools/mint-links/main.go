// Command mint-links prints signed portal links for a set of workspaces.
//
// It exists because access links are stateless signed tokens: nothing stores
// them, so a link that was not written down when it was issued cannot be
// recovered — it can only be minted again. The console can do this one workspace
// at a time behind an administrator login; handing a new team thirty links wants
// one command.
//
// The signing key is read from the environment and never printed. Callers are
// expected to pipe it in from the cluster secret rather than putting it on a
// command line, where it would land in shell history and process listings.
package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"wellspiking.ai/platform/kasm-manager/internal/security"
)

func main() {
	baseURL := flag.String("base-url", "", "portal base URL, for example https://portal.example")
	namespace := flag.String("namespace", "", "workspace namespace")
	names := flag.String("names", "", "comma-separated workspace names")
	subject := flag.String("subject", "team", "who the link is for, recorded in the token")
	days := flag.Int("days", 90, "how long the links stay valid")
	operator := flag.Bool("operator", false, "also mint the namespace's operator console link")
	flag.Parse()

	key := []byte(os.Getenv("SESSION_SIGNING_KEY"))
	if len(key) == 0 || *baseURL == "" || *namespace == "" {
		fmt.Fprintln(os.Stderr, "SESSION_SIGNING_KEY, -base-url and -namespace are required")
		os.Exit(2)
	}

	ttl := time.Duration(*days) * 24 * time.Hour
	base := strings.TrimSuffix(*baseURL, "/")

	if *operator {
		operators := security.NewOperatorManager(
			deriveKey(key, "kasm-manager/operator-grant/v1"),
			ttl,
			time.Now,
		)
		token, claims, err := operators.New(*namespace, *subject, ttl)
		if err != nil {
			fmt.Fprintln(os.Stderr, "mint operator link:", err)
			os.Exit(1)
		}
		fmt.Printf(
			"%s\t%s/ops/%s?t=%s\t%s\n",
			"OPERATOR",
			base,
			*namespace,
			token,
			claims.ExpiresAt.Format(time.RFC3339),
		)
	}

	if *names == "" {
		return
	}
	grants := security.NewGrantManager(
		deriveKey(key, "kasm-manager/workspace-grant/v1"),
		ttl,
		time.Now,
	)
	for _, name := range strings.Split(*names, ",") {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		token, claims, err := grants.New(*namespace, name, *subject, ttl)
		if err != nil {
			fmt.Fprintln(os.Stderr, "mint link for", name, err)
			os.Exit(1)
		}
		fmt.Printf(
			"%s\t%s/d/%s/%s?t=%s\t%s\n",
			name,
			base,
			*namespace,
			name,
			token,
			claims.ExpiresAt.Format(time.RFC3339),
		)
	}
}

// deriveKey mirrors how the running manager separates its signing keys, so a
// link minted here is accepted there — and a desktop grant still cannot be
// replayed as operator authority.
func deriveKey(key []byte, label string) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(label))
	return mac.Sum(nil)
}
