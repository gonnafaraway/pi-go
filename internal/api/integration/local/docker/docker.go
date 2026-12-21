package docker

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/usecase/evals"
)

// DockerOptions points to a trusted Pi source checkout and an evaluation-only
// auth file. Containers receive that file read-only. Artifacts must be new.
type DockerOptions struct {
	Repository string
	Artifacts  string
	AuthFile   string
	Provider   string
	Model      string
	Repeats    int
	Log        io.Writer
}

type Image struct {
	Name string `json:"name"`
	ID   string `json:"id"`
}

type Docker struct {
	options DockerOptions
	images  map[string]Image
	command func(context.Context, io.Writer, ...string) error
}

// BuildDocker builds and pins both upstream images by immutable ID.
func BuildDocker(ctx context.Context, o DockerOptions) (*Docker, error) {
	if o.Log == nil {
		o.Log = io.Discard
	}
	d := &Docker{options: o, command: func(ctx context.Context, out io.Writer, args ...string) error {
		cmd := exec.CommandContext(ctx, "docker", args...)
		cmd.Stdout = out
		cmd.Stderr = o.Log
		return cmd.Run()
	}}
	if err := d.build(ctx); err != nil {
		return nil, err
	}
	return d, nil
}

func (d *Docker) build(ctx context.Context) error {
	o := &d.options
	if o.Provider == "" || o.Model == "" || o.Repeats < 1 {
		return errors.New("expected provider, model and a positive repeat count")
	}
	for _, p := range []*string{&o.Repository, &o.Artifacts, &o.AuthFile} {
		if *p == "" || strings.ContainsAny(*p, ",\r\n") {
			return errors.New("missing or invalid evaluation path")
		}
		full, err := filepath.Abs(*p)
		if err != nil {
			return err
		}
		*p = full
	}
	if rel, err := filepath.Rel(o.Repository, o.AuthFile); err == nil && filepath.IsLocal(rel) {
		return errors.New("keep the evaluation auth file outside the Docker build context")
	}
	auth, err := os.ReadFile(o.AuthFile)
	if err != nil {
		return err
	}
	defer clear(auth)
	var creds map[string]json.RawMessage
	if json.Unmarshal(auth, &creds) != nil || len(creds[o.Provider]) == 0 {
		return errors.New("evaluation auth file is missing the provider")
	}
	if err = os.MkdirAll(filepath.Dir(o.Artifacts), 0o700); err != nil {
		return err
	}
	if err = os.Mkdir(o.Artifacts, 0o700); err != nil {
		return fmt.Errorf("create fresh evaluation directory: %w", err)
	}
	d.images = make(map[string]Image)
	sum := sha256.Sum256([]byte(o.Repository))
	file := filepath.Join(o.Repository, "packages", "evals", "docker", "Dockerfile")
	for _, variant := range []string{evals.Control, evals.Treatment} {
		tag := fmt.Sprintf("pi-evals-%x-%s:local", sum[:6], strings.ReplaceAll(variant, "_", "-"))
		if err = d.command(
			ctx,
			o.Log,
			"build",
			"--target",
			variant,
			"--tag",
			tag,
			"--file",
			file,
			o.Repository,
		); err != nil {
			return err
		}
		var id bytes.Buffer
		if err = d.command(ctx, &id, "image", "inspect", "--format", "{{.Id}}", tag); err != nil {
			return err
		}
		value := strings.TrimSpace(id.String())
		if !strings.HasPrefix(value, "sha256:") {
			return errors.New("missing Docker image ID")
		}
		d.images[variant] = Image{Name: tag, ID: value}
	}
	if d.images[evals.Control].ID == d.images[evals.Treatment].ID {
		return errors.New("both evaluation variants use the same image")
	}
	return nil
}

func (d *Docker) run(ctx context.Context, variant, dir string, entry ...string) error {
	o := d.options
	args := []string{
		"run",
		"--rm",
		"--read-only",
		"--tmpfs",
		"/tmp:rw,exec,mode=1777",
		"--tmpfs",
		"/repo/node_modules/.vite-temp:rw,exec,mode=1777",
		"--mount",
		"type=bind,source=" + dir + ",target=/artifacts",
		"--mount",
		"type=bind,source=" + o.AuthFile + ",target=/run/pi-eval-secrets/auth.json,readonly",
		"--env",
		"PI_EVAL_ARTIFACT_DIR=/artifacts",
		"--env",
		"PI_EVAL_RUNS_PER_VARIANT=" + strconv.Itoa(o.Repeats),
		"--env",
		"PI_EVAL_SANDBOX_UID=65532",
		"--env",
		"PI_EVAL_SANDBOX_GID=65532",
		"--env",
		"PI_PROVIDER=" + o.Provider,
		"--env",
		"PI_MODEL=" + o.Model,
	}
	if os.Getuid() >= 0 && os.Getgid() >= 0 {
		args = append(
			args,
			"--env",
			"PI_EVAL_ARTIFACT_UID="+strconv.Itoa(os.Getuid()),
			"--env",
			"PI_EVAL_ARTIFACT_GID="+strconv.Itoa(os.Getgid()),
		)
	}
	args = append(args, d.images[variant].ID)
	return d.command(ctx, o.Log, append(args, entry...)...)
}

func validFile(file string) bool {
	return filepath.IsLocal(file) && !strings.HasPrefix(file, "-") && !strings.Contains(file, `\`) &&
		path.Clean(file) == file &&
		strings.HasSuffix(file, ".docs.eval.ts")
}

func (d *Docker) discover(ctx context.Context, variant string, files []string, pattern string) ([]evals.Case, error) {
	dir := filepath.Join(d.options.Artifacts, "discovery", variant)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	args := []string{"--discover", "--project", "docs"}
	for _, file := range files {
		if !validFile(file) {
			return nil, errors.New("expected a relative eval file inside the container package")
		}
		args = append(args, file)
	}
	if pattern != "" {
		args = append(args, "--testNamePattern", pattern)
	}
	if err := d.run(ctx, variant, dir, args...); err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(dir, "discovered-tests.json"))
	if err != nil {
		return nil, err
	}
	cases, err := evals.Discover(raw)
	if err != nil {
		return nil, err
	}
	for i, c := range cases {
		file, ok := strings.CutPrefix(c.File, "/repo/packages/evals/")
		if !ok || !validFile(file) {
			return nil, errors.New("discovered test outside the evaluation package")
		}
		cases[i].File = file
	}
	return cases, nil
}

func (d *Docker) Plan(ctx context.Context, files []string, pattern string) ([]evals.Task, error) {
	control, err := d.discover(ctx, evals.Control, files, pattern)
	if err != nil {
		return nil, err
	}
	treatment, err := d.discover(ctx, evals.Treatment, files, pattern)
	if err != nil {
		return nil, err
	}
	if len(control) == 0 {
		return nil, errors.New("no matching evaluation cases")
	}
	compare := func(a, b evals.Case) int {
		return cmp.Or(cmp.Compare(a.FullName, b.FullName), cmp.Compare(a.File, b.File))
	}
	if !slices.Equal(
		slices.SortedFunc(slices.Values(control), compare),
		slices.SortedFunc(slices.Values(treatment), compare),
	) {
		return nil, errors.New("documentation variants discovered different cases")
	}
	return evals.Plan(control, d.options.Provider+"/"+d.options.Model, d.options.Repeats)
}

func (d *Docker) Run(ctx context.Context, task evals.Task) (evals.Result, error) {
	if _, ok := d.images[task.Variant]; !ok || !validFile(task.File) ||
		task.Model != d.options.Provider+"/"+d.options.Model {
		return evals.Result{}, errors.New("invalid Docker task")
	}
	dir := filepath.Join(d.options.Artifacts, "tasks", taskID(task))
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		return evals.Result{}, err
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		return evals.Result{}, err
	}
	exact := "^" + regexp.QuoteMeta(task.EvalSet+" "+task.CaseID) + "$"
	runErr := d.run(ctx, task.Variant, dir, "--project", "docs", task.File, "--testNamePattern", exact)
	if err := ctx.Err(); err != nil {
		return evals.Result{}, err
	}
	// A nonzero Vitest exit can still carry a valid failed run and its cost.
	file, err := os.Open(filepath.Join(dir, "vitest.json"))
	if err != nil {
		return evals.Result{}, errors.Join(runErr, err)
	}
	defer func() { _ = file.Close() }()
	return ReadVitest(task, file, d.options.Artifacts)
}
