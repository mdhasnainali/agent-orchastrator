package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

var (
	nameRe   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	prefixRe = regexp.MustCompile(`^[A-Za-z0-9._-]*$`)
)

// ProjectProblem is one bad value in a project. Repo is "" for a project-level value. Field is the
// name of the value: name, path, remote, prefix or layout.
type ProjectProblem struct{ Repo, Field, Msg string }

func (e *ProjectProblem) Error() string { return e.Msg }

func badProject(repo, field, format string, args ...any) error {
	return &ProjectProblem{repo, field, fmt.Sprintf(format, args...)}
}

// ValidateProject checks a project the way a run needs it. With disk set, each folder must exist,
// unless the repo has a remote: then the folder is made by a clone.
func ValidateProject(name string, p Project, disk bool) error {
	if !nameRe.MatchString(name) {
		return badProject("", "name", "name: use letters, digits, . _ - and no spaces, for example myapp")
	}
	if p.Path != "" && len(p.Repos) > 0 {
		return errors.New("use either path or repos, not both")
	}
	p = p.normalized(ExpandHome)
	if len(p.Repos) == 0 {
		return errors.New("add a path, or repos with a path each")
	}
	for _, k := range p.RepoNames() {
		r := p.Repos[k]
		switch {
		case !nameRe.MatchString(k):
			return badProject(k, "name", "repo name %q: use letters, digits, . _ - and no spaces", k)
		case r.Path == "":
			return badProject(k, "path", "repo %s: path is empty", k)
		case !prefixRe.MatchString(r.Prefix):
			return badProject(k, "prefix", "repo %s: prefix %q: use letters, digits, . _ -", k, r.Prefix)
		case r.Layout != "" && r.Layout != "bare" && r.Layout != "clone":
			return badProject(k, "layout", "repo %s: layout must be bare or clone, or left out", k)
		case r.Remote != "" && (strings.ContainsAny(r.Remote, " \t") || strings.HasPrefix(r.Remote, "-")):
			return badProject(k, "remote", "repo %s: %q is not a git URL, for example git@github.com:you/app.git", k, r.Remote)
		}
		if st, err := os.Stat(r.Path); disk && r.Remote == "" && (err != nil || !st.IsDir()) {
			return badProject(k, "path", "repo %s: folder %s does not exist", k, r.Path)
		}
	}
	return nil
}

// SaveProject checks the project and writes it to config.yaml under name. old is the name the project
// had before ("" for a new one), so a rename replaces it. Other parts of the file are kept.
func SaveProject(old, name string, p Project) (string, error) {
	name = strings.TrimSpace(name)
	if err := ValidateProject(name, p, true); err != nil {
		return "", err
	}
	var body yaml.Node
	if err := body.Encode(p); err != nil {
		return "", err
	}
	doc, projects, err := readProjects()
	if err != nil {
		return "", err
	}
	if i := keyIndex(projects, name); name != old && i >= 0 && !deleted(projects.Content[i+1]) {
		return "", fmt.Errorf("a project called %s already exists", name)
	}
	if i := keyIndex(projects, old); old != "" && i >= 0 && name != old {
		projects.Content = append(projects.Content[:i], projects.Content[i+2:]...)
	}
	if i := keyIndex(projects, name); i >= 0 {
		projects.Content[i+1] = &body
	} else {
		projects.Content = append(projects.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: name}, &body)
	}
	return name, writeDoc(doc)
}

// DeleteProject marks a project deleted in config.yaml: it is hidden, and the entry stays. Remove the
// deleted line to get it back. The repo folders are not touched.
func DeleteProject(name string) error {
	doc, projects, err := readProjects()
	if err != nil {
		return err
	}
	i := keyIndex(projects, name)
	if i < 0 || deleted(projects.Content[i+1]) {
		return fmt.Errorf("project %q is not in %s", name, Path())
	}
	body := projects.Content[i+1]
	if body.Kind != yaml.MappingNode {
		return fmt.Errorf("project %q in %s is not a mapping", name, Path())
	}
	body.Content = append(body.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: "deleted"},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "true"})
	return writeDoc(doc)
}

// deleted reports whether a project node has deleted: true.
func deleted(body *yaml.Node) bool {
	i := keyIndex(body, "deleted")
	return i >= 0 && body.Content[i+1].Value == "true"
}

// keyIndex is the position of key in a mapping node, or -1. The value is at the next position.
func keyIndex(m *yaml.Node, key string) int {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return i
		}
	}
	return -1
}

// readProjects reads config.yaml as nodes (so comments stay) and returns the file and its projects mapping.
func readProjects() (doc, projects *yaml.Node, err error) {
	doc = &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode}}}
	data, err := os.ReadFile(Path())
	if err != nil && !os.IsNotExist(err) {
		return nil, nil, err
	}
	if len(bytes.TrimSpace(data)) > 0 {
		if err := yaml.Unmarshal(data, doc); err != nil {
			return nil, nil, fmt.Errorf("%s: %w", Path(), err)
		}
	}
	top := doc.Content[0]
	if top.Kind != yaml.MappingNode {
		return nil, nil, fmt.Errorf("%s: the top level must be a mapping", Path())
	}
	i := keyIndex(top, "projects")
	if i < 0 || top.Content[i+1].Kind != yaml.MappingNode {
		value := &yaml.Node{Kind: yaml.MappingNode}
		if i >= 0 { // `projects:` with nothing under it
			top.Content[i+1] = value
		} else {
			top.Content = append(top.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: "projects"}, value)
		}
		return doc, value, nil
	}
	return doc, top.Content[i+1], nil
}

func writeDoc(doc *yaml.Node) error {
	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(Path()), 0o755); err != nil {
		return err
	}
	tmp := Path() + ".tmp"
	if err := os.WriteFile(tmp, out.Bytes(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, Path())
}
