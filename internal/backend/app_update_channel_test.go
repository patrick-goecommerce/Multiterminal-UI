package backend

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/patrick-goecommerce/Multiterminal-UI/internal/config"
)

// channelRelease builds a release the way the workflows publish one. A tag with a
// suffix is a prerelease, as in release-alpha.yml.
func channelRelease(version string) updateRelease {
	name := "mtui-setup-" + version + ".exe"
	portable := "mtui-portable-" + version + ".exe"
	r := updateRelease{
		TagName:    "v" + version,
		HTMLURL:    "https://example.com/" + version,
		Prerelease: strings.Contains(version, "-"),
	}
	for _, n := range []string{name, portable} {
		r.Assets = append(r.Assets,
			updateAsset{Name: n, BrowserDownloadURL: "https://example.com/" + n},
			updateAsset{Name: n + ".sha256", BrowserDownloadURL: "https://example.com/" + n + ".sha256"})
	}
	return r
}

// checkAgainst runs CheckForUpdates against the releases (see serveReleases).
func checkAgainst(t *testing.T, current, channel string, versions ...string) UpdateInfo {
	t.Helper()
	return serveReleases(t, current, channel, versions...).CheckForUpdates()
}

// serveReleases returns a service running as version `current` on `channel`,
// against a server that lists the given releases. It pages like GitHub does.
func serveReleases(t *testing.T, current, channel string, versions ...string) *AppService {
	t.Helper()
	var releases []updateRelease
	for _, v := range versions {
		releases = append(releases, channelRelease(v))
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		perPage := 30
		_, _ = fmt.Sscanf(r.URL.Query().Get("per_page"), "%d", &perPage)
		_ = json.NewEncoder(w).Encode(releases[:min(perPage, len(releases))])
	}))
	t.Cleanup(srv.Close)

	oldURL, oldVersion := releasesListURL, Version
	t.Cleanup(func() { releasesListURL, Version = oldURL, oldVersion })
	_, query, _ := strings.Cut(oldURL, "?")
	releasesListURL = srv.URL + "/?" + query
	Version = current

	return &AppService{cfg: config.Config{UpdateChannel: channel}}
}

func TestCheckForUpdates_Channels(t *testing.T) {
	tests := []struct {
		name      string
		current   string
		channel   string
		releases  []string // newest first, as GitHub lists them
		latest    string
		available bool
	}{
		{"alpha user is offered the stable release", "2.0.0-alpha.32", "alpha",
			[]string{"2.0.0", "2.0.0-alpha.32", "2.0.0-alpha.31", "1.18.3"}, "2.0.0", true},
		{"list position does not decide, the version does", "2.0.0-alpha.32", "alpha",
			[]string{"1.18.4", "2.0.0-alpha.32", "2.0.0", "2.0.0-alpha.31"}, "2.0.0", true},
		{"alpha user still gets the next alpha", "2.0.0-alpha.31", "alpha",
			[]string{"2.0.0-alpha.32", "2.0.0-alpha.31", "1.18.3"}, "2.0.0-alpha.32", true},
		{"alpha user moves on to the next line's alpha", "2.0.0", "alpha",
			[]string{"2.1.0-alpha.1", "2.0.0", "2.0.0-alpha.32"}, "2.1.0-alpha.1", true},
		{"stable release is not offered an older alpha", "2.0.0", "alpha",
			[]string{"2.0.0-alpha.33", "2.0.0", "2.0.0-alpha.32"}, "2.0.0", false},
		{"stable ignores prereleases", "2.0.0", "stable",
			[]string{"2.1.0-alpha.1", "2.0.0", "2.0.0-alpha.32"}, "2.0.0", false},
		{"stable gets the next stable release", "2.0.0", "stable",
			[]string{"2.2.0-alpha.1", "2.1.0", "2.0.0"}, "2.1.0", true},
		{"stable takes the highest version, not the newest entry", "2.0.0", "stable",
			[]string{"1.18.4", "2.1.0", "2.0.0"}, "2.1.0", true},
		{"alpha build on stable is not downgraded to v1", "2.0.0-alpha.32", "stable",
			[]string{"2.0.0-alpha.33", "2.0.0-alpha.32", "1.18.3"}, "1.18.3", false},
		{"empty channel means stable", "2.0.0", "",
			[]string{"2.1.0-alpha.1", "2.0.0"}, "2.0.0", false},
		{"unknown channel means stable", "2.0.0", "bogus",
			[]string{"2.1.0-alpha.1", "2.0.0"}, "2.0.0", false},
		{"unreadable tags are skipped", "2.0.0", "stable",
			[]string{"nightly", "2.1.0"}, "2.1.0", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			info := checkAgainst(t, tt.current, tt.channel, tt.releases...)
			if info.LatestVersion != tt.latest || info.UpdateAvailable != tt.available {
				t.Fatalf("got latest=%q available=%v, want %q %v",
					info.LatestVersion, info.UpdateAvailable, tt.latest, tt.available)
			}
			if tt.available && (info.AssetURL == "" || info.ChecksumURL == "") {
				t.Errorf("update offered without a download: %+v", info)
			}
		})
	}
}

// Alphas are frequent, stable releases are not: more than a dozen alphas after
// a stable release must not push it out of the list the check looks at.
func TestCheckForUpdates_StableBehindManyAlphas(t *testing.T) {
	var releases []string
	for n := 40; n >= 1; n-- {
		releases = append(releases, fmt.Sprintf("2.1.0-alpha.%d", n))
	}
	releases = append(releases, "2.0.0", "1.18.3")

	info := checkAgainst(t, "1.18.3", "stable", releases...)
	if info.LatestVersion != "2.0.0" || !info.UpdateAvailable {
		t.Errorf("got latest=%q available=%v, want 2.0.0 true", info.LatestVersion, info.UpdateAvailable)
	}
}

// Switching from alpha to stable between the check and the click must not
// install the old stable release over a newer build.
func TestApplyUpdate_RefusesADowngrade(t *testing.T) {
	a := serveReleases(t, "2.0.0-alpha.32", "stable", "2.0.0-alpha.33", "2.0.0-alpha.32", "1.18.3")
	err := a.ApplyUpdate()
	if err == nil || !strings.Contains(err.Error(), "not newer") {
		t.Errorf("ApplyUpdate() = %v, want a refusal because v1.18.3 is not newer", err)
	}
}
