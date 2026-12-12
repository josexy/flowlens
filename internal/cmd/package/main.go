// Command package applies the desktop GTK requirement to MyGo's generated
// install.sh and its checksum. Linux and macOS produce the same script.
package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 1 && args[0] == "-draft" {
		return prepare(".", []string{"install.sh"})
	}
	var cfg struct{ Out string }
	config, err := os.ReadFile("mygo.json")
	if err != nil {
		return err
	}
	if err = json.Unmarshal(config, &cfg); err != nil {
		return err
	}
	// Task passed these arguments to MyGo. Only -o changes its output path.
	for i, arg := range args {
		if (arg == "-o" || arg == "--o") && i+1 < len(args) {
			cfg.Out = args[i+1]
		}
		if _, out, ok := strings.Cut(arg, "="); ok && (strings.HasPrefix(arg, "-o=") || strings.HasPrefix(arg, "--o=")) {
			cfg.Out = out
		}
	}
	// With no installer or signing key, a Windows build may have no
	// distribution artifacts and therefore no checksum file.
	if _, err := os.Stat(filepath.Join(cfg.Out, "SHA256SUMS")); os.IsNotExist(err) {
		return nil
	}
	var names []string
	for _, target := range []string{"linux-amd64", "linux-arm64", "darwin-arm64", "darwin-amd64", "darwin-universal"} {
		names = append(names, filepath.Join(cfg.Out, target, "install.sh"))
	}
	return prepare(cfg.Out, names)
}

// Only touch files named by the current manifest. Another architecture's
// older local output can still exist under the same build directory.
func prepare(dir string, names []string) error {
	path := filepath.Join(dir, "SHA256SUMS")
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	sums := string(data)
	const suffix = "  install.sh"
	for line := range strings.Lines(sums) {
		old, match := strings.CutSuffix(strings.TrimSpace(line), suffix)
		if !match {
			continue
		}
		var next string
		for _, name := range names {
			raw, err := os.ReadFile(name)
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return err
			}
			if fmt.Sprintf("%x", sha256.Sum256(raw)) != old {
				continue
			}
			fixed, err := desktopInstaller(string(raw))
			if err != nil {
				return err
			}
			if err = os.WriteFile(name, []byte(fixed), 0755); err != nil {
				return err
			}
			next = fmt.Sprintf("%x", sha256.Sum256([]byte(fixed)))
		}
		if next == "" {
			return fmt.Errorf("no install.sh matches %s", path)
		}
		return os.WriteFile(path, []byte(strings.Replace(sums, old+suffix, next+suffix, 1)), 0644)
	}
	return nil
}

// MyGo beta.11 permits headless servers with no GTK at all. FlowLens needs
// a window. Keep the upstream checks for older versions and unknown caches.
func desktopInstaller(source string) (string, error) {
	const exception = "\t\t\tgrep -qF libgtk-3.so.0 \"$work/libs\" || return 0\n"
	const missing = "if [ -z \"$lib\" ]; then\n"
	const refusal = "\t\t\tfail \"$app_name needs GTK 4.14 or later"
	if strings.Count(source, missing+refusal) == 1 {
		return source, nil
	}
	if strings.Count(source, missing+exception+refusal) != 1 {
		return "", fmt.Errorf("review the generated install.sh GTK check before packaging this version of MyGo")
	}
	source = strings.Replace(source, missing+exception+refusal, missing+refusal, 1)
	source = strings.Replace(source, "or GTK 3 and no GTK 4", "or no GTK 4", 1)
	source = strings.Replace(source, "a cache (musl), and\n# with no GTK at all: a server, where the app runs without a window.", "a cache (musl).", 1)
	return source, nil
}
