package bpmpkg

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// BuildStep is the shared struct used for YAML decoding and execution.
type BuildStep struct {
	Run string `yaml:"run"`
}

// BuildFromManifest builds all packages described by YAML manifest(s).
func BuildFromManifest(paths []string) error {
	for _, p := range paths {
		m, err := LoadManifest(p)
		if err != nil {
			return err
		}
		if err := buildOneManifest(m); err != nil {
			return fmt.Errorf("%s: %w", filepath.Base(p), err)
		}
	}
	return nil
}

func buildOneManifest(m *Manifest) error {
	switch m.Kind {
	case "", "package":
		return buildPackageManifest(m)
	default:
		return fmt.Errorf("kind %q not implemented", m.Kind)
	}
}

func buildPackageManifest(m *Manifest) error {
	fmt.Printf("▶️  %s %s\n", m.Name, m.Version)

	arch := runtime.GOARCH

	// 1) Resolve source dir (git/archive/local/exec)
	srcDir, err := manifestFetchSource(m)
	if err != nil {
		return fmt.Errorf("fetch: %w", err)
	}

	// 2) Fresh buildroot for this package
	buildRoot := filepath.Join("buildroot", m.Name)
	_ = os.RemoveAll(buildRoot)
	if err := os.MkdirAll(buildRoot, 0o755); err != nil {
		return err
	}

	// 3) Execute steps with BUILDROOT exported
	if err := manifestExecuteSteps(srcDir, buildRoot, toBuildSteps(m.Build.Steps)); err != nil {
		return fmt.Errorf("steps: %w", err)
	}

	// --- packaging stage ---
	outDir := "dist"
	_ = os.MkdirAll(outDir, 0o755)
	arch = runtime.GOARCH

	opts := Options{
		InputType:   "dir",
		Name:        m.Name,
		Version:     m.Version,
		Chdir:       buildRoot,
		Prefix:      "/",
		Description: "",
	}

	for _, t := range []string{"deb", "rpm"} {
		opts.OutputType = t
		outFile, err := func() (string, error) {
			switch t {
			case "deb":
				return BuildDeb(&opts)
			case "rpm":
				return BuildRPM(&opts)
			default:
				return "", fmt.Errorf("unknown output type: %s", t)
			}
		}()
		if err != nil {
			fmt.Printf("❌ failed to build %s: %v\n", t, err)
			continue
		}

		// Compute target name (ensure arch always present)
		target := filepath.Join(outDir, fmt.Sprintf("%s_%s_%s.%s", m.Name, m.Version, arch, t))
		if err := os.Rename(outFile, target); err != nil {
			// fallback if the source file is already in cwd with a different name
			if copyErr := copyFile(outFile, target); copyErr != nil {
				return fmt.Errorf("cannot move %s -> %s: %v / %v", outFile, target, err, copyErr)
			}
		}
		fmt.Printf("✅ built %s\n", target)
	}
	return nil
}

// manifestFetchSource returns the directory where build steps should run.
func manifestFetchSource(m *Manifest) (string, error) {
	base := filepath.Join("checkouts", m.Name+"-"+m.Version)
	_ = os.RemoveAll(base)
	_ = os.MkdirAll("checkouts", 0o755)

	// Mutually exclusive URL vs Fetch
	if m.Source.URL != "" && m.Source.Fetch != "" {
		return "", fmt.Errorf("manifest invalid: both url and fetch present")
	}

	// Archive URL (tar.*, zip, etc.) – naive fetch+extract
	if m.Source.URL != "" {
		fmt.Printf("🌐 fetching: %s\n", m.Source.URL)
		out := filepath.Join("checkouts", "source.tar.gz")
		if err := runLogged(".", "curl", "-fSL", m.Source.URL, "-o", out); err != nil {
			return "", err
		}
		if err := runLogged("checkouts", "tar", "-xf", "source.tar.gz"); err != nil {
			return "", err
		}
		return firstDir("checkouts"), nil
	}

	// Custom fetch command (user-provided)
	if m.Source.Fetch != "" {
		fmt.Printf("⚙️  custom fetch\n")
		if err := runShell(".", m.Source.Fetch); err != nil {
			return "", err
		}
		return firstDir("checkouts"), nil
	}

	// Git checkout by tag
	if m.Source.Method == "git" {
		if m.Repo == "" || m.Source.Tag == "" {
			return "", fmt.Errorf("git fetch requires repo and tag")
		}
		fmt.Printf("📥 cloning %s @ %s\n", m.Repo, m.Source.Tag)
		if err := runLogged(".", "git", "clone", "--depth", "1", "--branch", m.Source.Tag, m.Repo, base); err != nil {
			return "", err
		}
		return base, nil
	}

	// Local source: treat repo "", ".", or "local" as current directory
	if m.Source.Method == "local" {
		if m.Repo == "" || m.Repo == "." || m.Repo == "local" {
			return ".", nil
		}
		return m.Repo, nil
	}

	return "", fmt.Errorf("no valid source")
}

func toBuildSteps(raw []struct {
	Run string `yaml:"run"`
}) []BuildStep {
	out := make([]BuildStep, len(raw))
	for i, s := range raw {
		out[i] = BuildStep{Run: s.Run}
	}
	return out
}

func manifestExecuteSteps(srcDir, buildRoot string, steps []BuildStep) error {
	env := os.Environ()
	env = append(env, "BUILDROOT="+buildRoot)
	for i, s := range steps {
		fmt.Printf("🔧 step %d: %s\n", i+1, s.Run)
		if err := runShellEnv(srcDir, s.Run, env); err != nil {
			return fmt.Errorf("step %d failed: %w", i+1, err)
		}
	}
	return nil
}

// --- helpers ---

func runLogged(dir string, cmd string, args ...string) error {
	c := exec.Command(cmd, args...)
	c.Dir = dir
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	return c.Run()
}

func runShell(dir, script string) error {
	return runShellEnv(dir, script, os.Environ())
}

func runShellEnv(dir, script string, env []string) error {
	c := exec.Command("bash", "-c", script)
	c.Dir = dir
	c.Env = env
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	return c.Run()
}

func firstDir(base string) string {
	ents, _ := os.ReadDir(base)
	for _, e := range ents {
		if e.IsDir() {
			return filepath.Join(base, e.Name())
		}
	}
	return base
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Close()
}
