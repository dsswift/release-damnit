package land

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/dsswift/release-damnit/internal/config"
	"github.com/dsswift/release-damnit/internal/extrafile"
	"github.com/dsswift/release-damnit/internal/git"
)

// A release rewrites the version in every extra file. A change to a line
// beside that version, such as a plugin manifest's description, then
// conflicts with each release that lands meanwhile, though the two never
// disagree: the version belongs to the release, the rest to the change.

// settleVersions resolves the merge or rebase stopped in dir when every
// conflicted file is an extra file in which main's side changed only the
// version. Each file becomes the change's own, with main's version written in
// by the same writer a release uses. It answers false and touches nothing when
// any conflict is of another kind.
func settleVersions(dir string, files []string) (bool, error) {
	if len(files) == 0 {
		return false, nil
	}
	cfg, err := config.Load(dir)
	if err != nil {
		return false, nil
	}
	type owner struct {
		pkg  *config.Package
		file config.ExtraFile
	}
	owners := map[string]owner{}
	for _, pkg := range cfg.Packages {
		for _, f := range pkg.ExtraFiles {
			owners[pkg.RepoPath(f.Path)] = owner{pkg, f}
		}
	}

	settled := map[string]string{}
	for _, path := range files {
		o, ok := owners[path]
		if !ok {
			return false, nil
		}
		// Stage 1 is the common base, 2 is main's side, 3 is the change's.
		var stage [3]string
		for i := range stage {
			data, err := git.Raw(dir, "show", fmt.Sprintf(":%d:%s", i+1, path))
			if err != nil {
				return false, nil
			}
			stage[i] = string(data)
		}
		version := o.pkg.CurrentVersion
		if bumped, err := extrafile.Apply(stage[0], o.file, version); err != nil || bumped != stage[1] {
			return false, nil
		}
		mine, err := extrafile.Apply(stage[2], o.file, version)
		if err != nil {
			return false, nil
		}
		settled[path] = mine
	}

	for path, content := range settled {
		full := filepath.Join(dir, filepath.FromSlash(path))
		info, err := os.Stat(full)
		if err != nil {
			return false, err
		}
		if err := os.WriteFile(full, []byte(content), info.Mode().Perm()); err != nil {
			return false, err
		}
		if _, err := git.Output(dir, "add", "--", path); err != nil {
			return false, err
		}
	}
	return true, nil
}
