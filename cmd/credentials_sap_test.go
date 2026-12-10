package cmd

import (
	"slices"
	"strings"
	"testing"

	"github.com/mmolotov/cx_hac_ccv2_helper/internal/config"
)

func TestSetSAPPassword(t *testing.T) {
	store := &config.CredentialsStore{Projects: map[string]config.ProjectCreds{
		"shop": {Subscriptions: map[string]config.SubCreds{
			"t1": {SAPLogin: "S0012345", SAPPassword: "old"},
			"t2": {SAPLogin: "s0012345", SAPPassword: "old"}, // same S-user, other case
		}},
		"other": {Subscriptions: map[string]config.SubCreds{
			"t1": {SAPLogin: "S0099999", SAPPassword: "keep"},
		}},
		"local": {HACPassword: "x"}, // direct project: no subscriptions
	}}

	if got := sapLogins(store); len(got) != 2 || !strings.EqualFold(got[0], "S0012345") || got[1] != "S0099999" {
		t.Errorf("sapLogins = %v, want [S0012345 (any case) S0099999]", got)
	}

	updated := setSAPPassword(store, "S0012345", "new")
	if want := []string{"shop/t1", "shop/t2"}; !slices.Equal(updated, want) {
		t.Errorf("updated = %v, want %v", updated, want)
	}
	for _, sub := range []string{"t1", "t2"} {
		if p := store.Projects["shop"].Subscriptions[sub].SAPPassword; p != "new" {
			t.Errorf("shop/%s password = %q, want new", sub, p)
		}
	}
	if p := store.Projects["other"].Subscriptions["t1"].SAPPassword; p != "keep" {
		t.Errorf("other S-user changed: %q", p)
	}
	if got := setSAPPassword(store, "nobody", "x"); len(got) != 0 {
		t.Errorf("unknown login updated %v", got)
	}
}

func TestSAPPasswordOf(t *testing.T) {
	store := &config.CredentialsStore{Projects: map[string]config.ProjectCreds{
		"shop": {Subscriptions: map[string]config.SubCreds{"t1": {SAPLogin: "S0012345", SAPPassword: "pw"}}},
	}}
	if pwd, ok := sapPasswordOf(store, "s0012345"); !ok || pwd != "pw" {
		t.Errorf("known S-user: %q, %v", pwd, ok)
	}
	if _, ok := sapPasswordOf(store, "S0099999"); ok {
		t.Error("unknown S-user reported as known")
	}
}
