package extrafile

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/dsswift/release-damnit/internal/config"
)

// Update writes newVersion into one extra file of pkg. The file must exist:
// a configured extra file that is missing is a config error, not something
// to create.
func Update(repoRoot string, pkg *config.Package, file config.ExtraFile, newVersion string) error {
	rel := pkg.RepoPath(file.Path)
	path := filepath.Join(repoRoot, filepath.FromSlash(rel))

	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("extra file %s: %w", rel, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("extra file %s: %w", rel, err)
	}

	updated, err := Apply(string(data), file, newVersion)
	if err != nil {
		return fmt.Errorf("extra file %s: %w", rel, err)
	}

	return os.WriteFile(path, []byte(updated), info.Mode().Perm())
}

// Apply writes newVersion into the content of one extra file, the way its
// kind carries the version, and changes nothing else.
func Apply(content string, file config.ExtraFile, newVersion string) (string, error) {
	switch file.Kind {
	case config.ExtraFileGeneric:
		return UpdateGeneric(content, newVersion)
	case config.ExtraFileJSON:
		return UpdateJSON(content, file.JSONPath, newVersion)
	}
	return "", fmt.Errorf("unsupported extra-file type %q", file.Kind)
}
