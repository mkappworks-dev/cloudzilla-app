package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/mkappworks-dev/cloudzilla-app/internal/cli"
	"github.com/spf13/cobra"
)

func releaseCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{Use: "release", Short: "Work with releases and their files"}
	cmd.AddCommand(releaseListCmd(a), releaseCreateCmd(a), releaseUploadCmd(a), releasePublishCmd(a), releaseDownloadCmd(a))
	return cmd
}

func releaseWebURL(host string, r cli.Repo, tag string) string {
	return host + "/" + r.String() + "/releases/tag/" + url.PathEscape(tag)
}

func releaseListCmd(a *app) *cobra.Command {
	var flag string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List releases, newest first",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			_, c, target, err := a.repoClient(flag)
			if err != nil {
				return err
			}
			releases, err := c.ListReleases(cmd.Context(), target)
			if err != nil {
				return err
			}
			if a.jsonOut() {
				raws := make([]json.RawMessage, len(releases))
				for i, r := range releases {
					raws[i] = r.Raw
				}
				return a.printJSON(raws)
			}
			if len(releases) == 0 {
				_, err := fmt.Fprintln(a.stdout, "No releases")
				return err
			}
			latest, _, err := c.LatestRelease(cmd.Context(), target)
			if err != nil {
				return err
			}
			tw := tabwriter.NewWriter(a.stdout, 0, 4, 2, ' ', 0)
			_, _ = fmt.Fprintln(tw, "TAG\tTITLE\tFLAGS\tFILES\tPUBLISHED")
			for _, r := range releases {
				published := "-"
				if r.PublishedAt != nil {
					published = r.PublishedAt.Local().Format("2006-01-02")
				}
				_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%s\n", r.TagName, shorten(r.Name, 50), releaseFlags(r, latest.ID), len(r.Assets), published)
			}
			return tw.Flush()
		},
	}
	addRepoFlag(cmd, &flag)
	return cmd
}

func releaseFlags(r cli.Release, latestID int64) string {
	var flags []string
	if r.ID == latestID {
		flags = append(flags, "latest")
	}
	if r.IsDraft {
		flags = append(flags, "draft")
	}
	if r.IsPrerelease {
		flags = append(flags, "pre-release")
	}
	return strings.Join(flags, ", ")
}

func releaseCreateCmd(a *app) *cobra.Command {
	var flag string
	var p cli.CreateRelease
	var bf bodyFlags
	cmd := &cobra.Command{
		Use:   "create <tag> [files...]",
		Short: "Create a release and upload its files (needs a token with repo:write)",
		Long: "Create a release for a tag. With files, it stays a draft until the last one is uploaded. A tag that doesn't\n" +
			"exist is refused, unless --target says where to create it.",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			p.TagName = args[0]
			files, err := localFiles(args[1:])
			if err != nil {
				return err
			}
			creds, c, target, err := a.repoClient(flag)
			if err != nil {
				return err
			}
			if err := checkTag(ctx, c, target, p); err != nil {
				return err
			}
			if p.Body, err = a.readBody(ctx, bf, cmd); err != nil {
				return err
			}
			publish := !p.IsDraft && len(files) > 0
			p.IsDraft = p.IsDraft || publish
			rel, err := c.CreateRelease(ctx, target, p)
			if err != nil {
				var e *cli.Error
				if p.Target != "" && errors.As(err, &e) && e.Status == http.StatusInternalServerError {
					return fmt.Errorf("%w; is --target %s a branch, a tag or a commit of %s?", err, p.Target, target)
				}
				return err
			}
			for i, f := range files {
				if _, err := a.upload(ctx, c, target, rel.ID, f); err != nil {
					return fmt.Errorf("uploading %s: %w\n%s", f.path, err, unfinished(flag, rel.TagName, files[i:], publish))
				}
			}
			if publish {
				if _, err := c.PublishRelease(ctx, target, rel.ID); err != nil {
					return fmt.Errorf("publishing: %w\n%s", err, unfinished(flag, rel.TagName, nil, true))
				}
			}
			if a.jsonOut() {
				if rel, err = c.GetRelease(ctx, target, rel.ID); err != nil {
					return err
				}
				return a.printJSON(rel.Raw)
			}
			verb := "Published"
			if p.IsDraft && !publish {
				verb = "Created the draft"
			}
			_, err = fmt.Fprintf(a.stdout, "%s %s\n%s\n", verb, rel.TagName, releaseWebURL(creds.Host, target, rel.TagName))
			return err
		},
	}
	addRepoFlag(cmd, &flag)
	addBodyFlags(cmd, &bf)
	f := cmd.Flags()
	f.StringVarP(&p.Name, "title", "t", "", "title (default: the tag)")
	f.StringVar(&p.Target, "target", "", "create the tag here: a branch, a tag or a commit")
	f.BoolVarP(&p.IsDraft, "draft", "d", false, "leave it a draft, which only writers see")
	f.BoolVar(&p.IsPrerelease, "prerelease", false, "mark it as a pre-release")
	return cmd
}

// checkTag stops a typo in the tag from becoming a new public tag: the server would create a missing one by itself.
func checkTag(ctx context.Context, c *cli.Client, repo cli.Repo, p cli.CreateRelease) error {
	tags, err := c.ListTags(ctx, repo)
	if err != nil {
		return err
	}
	exists := slices.ContainsFunc(tags, func(t cli.Tag) bool { return t.Name == p.TagName })
	switch {
	case exists && p.Target != "":
		return fmt.Errorf("the tag %s already exists, so --target can't place it; leave --target out to release it where it is", p.TagName)
	case !exists && p.Target == "":
		return fmt.Errorf("%s has no tag %s; push it first, or pass --target <branch> to create it there", repo, p.TagName)
	}
	return nil
}

func unfinished(flag, tag string, left []localFile, publish bool) string {
	repo := ""
	if flag != "" {
		repo = " -R " + shellQuote(flag)
	}
	msg := tag + " is still a draft. To finish it:"
	if len(left) > 0 {
		msg += "\n  cz release upload " + shellQuote(tag)
		for _, f := range left {
			msg += " " + shellQuote(f.path)
		}
		msg += repo
	}
	if publish {
		msg += "\n  cz release publish " + shellQuote(tag) + repo
	}
	return msg
}

func shellQuote(s string) string {
	if s != "" && !strings.ContainsFunc(s, func(r rune) bool {
		return !strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._-/@+:,=", r)
	}) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

type localFile struct {
	path string
	size int64
}

// localFiles checks every file before anything is created or sent.
func localFiles(paths []string) ([]localFile, error) {
	files := make([]localFile, len(paths))
	names := map[string]string{}
	for i, p := range paths {
		f, err := os.Open(p)
		if err != nil {
			return nil, err
		}
		st, err := f.Stat()
		_ = f.Close()
		if err != nil {
			return nil, err
		}
		if !st.Mode().IsRegular() {
			return nil, fmt.Errorf("%s is not a regular file", p)
		}
		name := filepath.Base(p)
		if other, twice := names[name]; twice {
			return nil, fmt.Errorf("%s and %s have the same name; a release holds one file of each name", other, p)
		}
		names[name] = p
		files[i] = localFile{p, st.Size()}
	}
	return files, nil
}

func (a *app) upload(ctx context.Context, c *cli.Client, repo cli.Repo, releaseID int64, lf localFile) (cli.Asset, error) {
	f, err := os.Open(lf.path)
	if err != nil {
		return cli.Asset{}, err
	}
	defer func() { _ = f.Close() }()
	asset, err := c.UploadAsset(ctx, repo, releaseID, filepath.Base(lf.path), f, lf.size)
	if err != nil {
		return cli.Asset{}, err
	}
	if !a.jsonOut() {
		_, _ = fmt.Fprintf(a.stdout, "Uploaded %s\n", asset.Name)
		if asset.Name != filepath.Base(lf.path) {
			_, _ = fmt.Fprintf(a.stdout, "  (the server renamed it from %s)\n", filepath.Base(lf.path))
		}
	}
	return asset, nil
}

func releaseUploadCmd(a *app) *cobra.Command {
	var flag string
	cmd := &cobra.Command{
		Use:   "upload <tag> <files...>",
		Short: "Add files to a release (needs a token with repo:write)",
		Args:  cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			files, err := localFiles(args[1:])
			if err != nil {
				return err
			}
			_, c, target, err := a.repoClient(flag)
			if err != nil {
				return err
			}
			rel, err := c.ReleaseByTag(ctx, target, args[0])
			if err != nil {
				return err
			}
			raws := make([]json.RawMessage, 0, len(files))
			for i, f := range files {
				asset, err := a.upload(ctx, c, target, rel.ID, f)
				if err != nil {
					return fmt.Errorf("uploading %s: %w (%d of %d files uploaded)", f.path, err, i, len(files))
				}
				raws = append(raws, asset.Raw)
			}
			if a.jsonOut() {
				return a.printJSON(raws)
			}
			return nil
		},
	}
	addRepoFlag(cmd, &flag)
	return cmd
}

func releasePublishCmd(a *app) *cobra.Command {
	var flag string
	cmd := &cobra.Command{
		Use:   "publish <tag>",
		Short: "Publish a draft release (needs a token with repo:write)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			creds, c, target, err := a.repoClient(flag)
			if err != nil {
				return err
			}
			rel, err := c.ReleaseByTag(cmd.Context(), target, args[0])
			if err != nil {
				return err
			}
			if rel, err = c.PublishRelease(cmd.Context(), target, rel.ID); err != nil {
				return err
			}
			if a.jsonOut() {
				return a.printJSON(rel.Raw)
			}
			_, err = fmt.Fprintf(a.stdout, "Published %s\n%s\n", rel.TagName, releaseWebURL(creds.Host, target, rel.TagName))
			return err
		},
	}
	addRepoFlag(cmd, &flag)
	return cmd
}

type downloaded struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

func releaseDownloadCmd(a *app) *cobra.Command {
	var flag, dir string
	var patterns []string
	var clobber bool
	cmd := &cobra.Command{
		Use:   "download [tag]",
		Short: "Download the files of a release (default: the latest one)",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			for _, p := range patterns {
				if _, err := path.Match(p, ""); err != nil {
					return fmt.Errorf("--pattern %q: %w", p, err)
				}
			}
			_, c, target, err := a.repoClient(flag)
			if err != nil {
				return err
			}
			var rel cli.Release
			if len(args) > 0 {
				rel, err = c.ReleaseByTag(ctx, target, args[0])
			} else {
				var ok bool
				if rel, ok, err = c.LatestRelease(ctx, target); err == nil && !ok {
					err = fmt.Errorf("%s has no published release", target)
				}
			}
			if err != nil {
				return err
			}
			assets, err := matching(rel, patterns)
			if err != nil {
				return err
			}
			if err := checkTargets(dir, assets, clobber); err != nil {
				return err
			}
			if err := os.MkdirAll(dir, 0o777); err != nil {
				return err
			}
			done := make([]downloaded, 0, len(assets))
			for _, asset := range assets {
				to := filepath.Join(dir, asset.Name)
				if err := download(ctx, c, asset, to, clobber); err != nil {
					return fmt.Errorf("downloading %s: %w", asset.Name, err)
				}
				done = append(done, downloaded{asset.Name, to, asset.Size, asset.SHA256})
				if !a.jsonOut() {
					_, _ = fmt.Fprintf(a.stdout, "Downloaded %s\n", to)
				}
			}
			if a.jsonOut() {
				return a.printJSON(done)
			}
			return nil
		},
	}
	addRepoFlag(cmd, &flag)
	f := cmd.Flags()
	f.StringArrayVarP(&patterns, "pattern", "p", nil, "only files whose name matches, e.g. '*.tar.gz' (repeatable)")
	f.StringVarP(&dir, "dir", "D", ".", "directory to write to; created when missing")
	f.BoolVar(&clobber, "clobber", false, "overwrite files that exist")
	return cmd
}

func matching(rel cli.Release, patterns []string) ([]cli.Asset, error) {
	if len(rel.Assets) == 0 {
		return nil, fmt.Errorf("the release %s has no files", rel.TagName)
	}
	if len(patterns) == 0 {
		return rel.Assets, nil
	}
	var out []cli.Asset
	names := make([]string, len(rel.Assets))
	for i, asset := range rel.Assets {
		names[i] = asset.Name
		if slices.ContainsFunc(patterns, func(p string) bool { ok, _ := path.Match(p, asset.Name); return ok }) {
			out = append(out, asset)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no file of %s matches; it has: %s", rel.TagName, strings.Join(names, ", "))
	}
	return out, nil
}

func checkTargets(dir string, assets []cli.Asset, clobber bool) error {
	for _, asset := range assets {
		// The name comes from the server and must not lead out of dir. A colon starts a drive or a stream on Windows.
		if !filepath.IsLocal(asset.Name) || asset.Name == "." || strings.ContainsAny(asset.Name, `/\:`) {
			return fmt.Errorf("refusing the file name %q", asset.Name)
		}
		if !clobber {
			if err := absent(filepath.Join(dir, asset.Name)); err != nil {
				return err
			}
		}
	}
	return nil
}

func absent(p string) error {
	_, err := os.Lstat(p)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return err
	}
	return fmt.Errorf("%s exists; pass --clobber to overwrite it", p)
}

// download writes to a temporary name first, so that to is never half a file or one with the wrong contents.
func download(ctx context.Context, c *cli.Client, asset cli.Asset, to string, clobber bool) (err error) {
	body, err := c.OpenAsset(ctx, asset)
	if err != nil {
		return err
	}
	defer func() { _ = body.Close() }()
	// Not os.CreateTemp, whose files only their owner can read.
	tmp := filepath.Join(filepath.Dir(to), ".cz-download-"+rand.Text())
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
	if err != nil {
		return err
	}
	defer func() {
		_ = f.Close()
		if err != nil {
			_ = os.Remove(tmp)
		}
	}()
	sum := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, sum), io.LimitReader(body, asset.Size+1))
	if err != nil {
		return err
	}
	if got := hex.EncodeToString(sum.Sum(nil)); n != asset.Size || !strings.EqualFold(got, asset.SHA256) {
		return errors.New("the contents don't match the SHA-256 the server names; nothing was kept")
	}
	if err := f.Close(); err != nil {
		return err
	}
	if !clobber {
		// Again: it may have appeared since, and on some file systems a.txt and A.txt are one file.
		if err := absent(to); err != nil {
			return err
		}
	}
	return os.Rename(tmp, to)
}
