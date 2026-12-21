package roam

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestChoose(t *testing.T) {
	c, err := Choose([]string{"--pi=bad.name", "--pi", "dev_2"})
	if err != nil || filepath.Base(c.Dir) != "dev_2" || filepath.Base(filepath.Dir(c.Dir)) != "pis" {
		t.Fatal(c, err)
	}
	c, err = Choose(nil)
	if err != nil || filepath.Base(c.Dir) != "default" {
		t.Fatal(c, err)
	}
	c, err = Choose([]string{"--updated", "--dir=custom profile"})
	if err != nil || !filepath.IsAbs(c.Dir) || filepath.Base(c.Dir) != "custom profile" {
		t.Fatal(c, err)
	}
	for _, args := range [][]string{{"--pi", "a", "--dir", "b"}, {"--pi="}, {"--dir"}, {"--pi", "../dev"}, {"--pi", "DEV"}, {"--pi", strings.Repeat("x", 33)}} {
		if _, err := Choose(args); err == nil {
			t.Error("accepted", args)
		}
	}
}

func TestLegacyProfileIsExplicit(t *testing.T) {
	modern, err := Choose([]string{"--pi", "demo"})
	if err != nil || modern.Protocol != PiRoam {
		t.Fatal(modern, err)
	}
	old, err := Choose([]string{"--legacy-p4", "--dir", modern.Dir})
	if err != nil || old.Dir != modern.Dir || old.Protocol != LegacyP4 {
		t.Fatal(old, err)
	}
}

func TestOwnerLinkIsLocal(t *testing.T) {
	const origin = "http://127.0.0.1:1234"
	for _, prefix := range []string{"/_p4/", "/_pi-roam/"} {
		if !validOwnerLink(origin, origin+prefix+"sign-in/owner/#sample") {
			t.Fatal(prefix)
		}
	}
	for _, input := range []string{
		origin + "/_p4/sign-in/owner/", origin + "/_p4/sign-in/other/#token",
		origin + "/_p4/sign-in/%6fwner/#token", "http://127.0.0.1:4321/_p4/sign-in/owner/#token",
		"http://name@127.0.0.1:1234/_p4/sign-in/owner/#token", "https://example.org/_p4/sign-in/owner/#token",
	} {
		if validOwnerLink(origin, input) {
			t.Error("unexpected owner URL", input)
		}
	}
}
