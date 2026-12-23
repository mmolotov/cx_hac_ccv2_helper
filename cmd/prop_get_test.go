package cmd

import (
	"strings"
	"testing"
)

func TestPropGetScript(t *testing.T) {
	for key, want := range map[string]string{
		"mail.from":   `toJson(['mail.from'].findAll { c.containsKey(it) }.take(201)`,
		"it's":        `['it\'s']`,
		"mail.*.port": `toJson(c.getKeys().findAll { it ==~ '(?i)mail\\..*\\.port' }.sort().take(201)`,
		"'*":          `it ==~ '(?i)\'.*'`,
	} {
		if got := propGetScript(key); !strings.Contains(got, want) {
			t.Errorf("propGetScript(%q) = %s, want %s in it", key, got, want)
		}
	}
}

func TestIsSecret(t *testing.T) {
	for _, key := range []string{"db.password", "crm.auth.pw.de", "initialpassword.admin", "ldap.ssl.caPassphrase", "oauth2.client.clientSecret",
		"shop.apiKey", "shop.apiKeyDe", "maps.api.key.de", "merchant.key", "azure.storage.account.connection-string", "crm.accessToken"} {
		if !isSecret(key, "x") {
			t.Errorf("%s must be hidden", key)
		}
	}
	for _, value := range []string{"DefaultEndpointsProtocol=https;AccountName=shop;AccountKey=x==;EndpointSuffix=core.windows.net",
		"jdbc:sqlserver://db:1433;user=shop;password=x", "https://shop.blob.core.windows.net/c?sv=2024&sig=x", "http://user:x@proxy:3128"} {
		if !isSecret("a.connection", value) {
			t.Errorf("%q must be hidden", value)
		}
	}
	for key, value := range map[string]string{"mail.from": "x", "sso.keystore.location": "x", "search.keywords": "x",
		"db.password": "", "password.check.enabled": "true", "db.url": "jdbc:sqlserver://db:1433;databaseName=shop;loginTimeout=10",
		"site.url": "https://shop.example.com:9002/de?site=shop@home"} {
		if isSecret(key, value) {
			t.Errorf("%s = %q must stay visible", key, value)
		}
	}
}
