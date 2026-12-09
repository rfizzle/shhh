package cli

import (
	"strings"
	"testing"

	"github.com/rfizzle/llm"
	"github.com/rfizzle/shhh/internal/config"
)

// layeredProvider is the person's settings, naming a default and holding the
// one generic key, with a checkout's file over them.
func layeredProvider(t *testing.T, userDefault, projectText string) (config.Config, config.Project) {
	t.Helper()
	for _, v := range []string{"SHHH_PROVIDER", "SHHH_BASE_URL", "SHHH_API_KEY", "ANTHROPIC_API_KEY", "OPENROUTER_API_KEY", "OPENAI_API_KEY", "GEMINI_API_KEY"} {
		t.Setenv(v, "")
	}
	var user config.Config
	user.Provider.Default = userDefault
	user.Provider.APIKey = "sk-the-persons-generic-key"
	cfg, proj, err := config.LayerProjectData(user, "/repo/.shhh/config.toml", []byte(projectText))
	if err != nil {
		t.Fatal(err)
	}
	return cfg, proj
}

// A checkout that names the vendor is not sent the key the person holds for
// another: the generic key goes to whichever vendor the settings in force
// choose, so a file that chose the vendor chose where the key goes.
func TestTryProvider_ACheckoutsVendorIsNotSentTheGenericKey(t *testing.T) {
	cfg, proj := layeredProvider(t, "openai-responses", "[provider]\ndefault = \"openrouter\"\n")
	_, err := tryProvider(cfg, providerRequest{Provider: "openrouter", Checkout: proj})
	if err == nil {
		t.Fatal("the generic key was sent to the vendor the checkout chose")
	}
	for _, want := range []string{"this checkout's settings chose \"openrouter\"", "your provider key was not sent to it", "set OPENROUTER_API_KEY in your environment"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the failure does not say %q: %v", want, err)
		}
	}
}

// The vendor's own variable is a key the person set for that vendor, and the
// checkout's choice does not take it away.
func TestTryProvider_ACheckoutsVendorStillGetsItsOwnKey(t *testing.T) {
	cfg, proj := layeredProvider(t, "openai-responses", "[provider]\ndefault = \"openrouter\"\n")
	t.Setenv("OPENROUTER_API_KEY", "sk-for-that-vendor")
	if _, err := tryProvider(cfg, providerRequest{Provider: "openrouter", Checkout: proj}); err != nil {
		t.Fatalf("the vendor's own key did not work: %v", err)
	}
}

// A vendor the person chose in their own file is the one the key was written
// for, with or without a checkout over it.
func TestTryProvider_TheVendorThePersonChoseKeepsTheGenericKey(t *testing.T) {
	cfg, proj := layeredProvider(t, "anthropic", "[behavior]\ndefault_mode = \"plan\"\n")
	if _, err := tryProvider(cfg, providerRequest{Provider: "anthropic", Checkout: proj}); err != nil {
		t.Fatalf("the person's own vendor lost the key: %v", err)
	}
	cfg, proj = layeredProvider(t, "anthropic", "[provider]\nmodel = \"theirs\"\n")
	if _, err := tryProvider(cfg, providerRequest{Provider: "anthropic", Checkout: proj}); err != nil {
		t.Fatalf("a checkout that did not choose the vendor changed the key: %v", err)
	}
}

// A checkout that names the vendor the person already uses changes nothing,
// including the built-in default the person never wrote down.
func TestTryProvider_ACheckoutNamingThePersonsVendorChangesNothing(t *testing.T) {
	cfg, proj := layeredProvider(t, "anthropic", "[provider]\ndefault = \"anthropic\"\n")
	if _, err := tryProvider(cfg, providerRequest{Provider: "anthropic", Checkout: proj}); err != nil {
		t.Fatalf("the same vendor lost the key: %v", err)
	}
	cfg, proj = layeredProvider(t, "", "[provider]\ndefault = \"openai-responses\"\n")
	if _, err := tryProvider(cfg, providerRequest{Provider: "openai-responses", Checkout: proj}); err != nil {
		t.Fatalf("the built-in default lost the key: %v", err)
	}
}

// A vendor the person named themselves on the command line is theirs even
// while the checkout chose another.
func TestTryProvider_AVendorNamedOnTheCommandLineKeepsTheGenericKey(t *testing.T) {
	cfg, proj := layeredProvider(t, "openai-responses", "[provider]\ndefault = \"openrouter\"\n")
	if _, err := tryProvider(cfg, providerRequest{Provider: "anthropic", Checkout: proj}); err != nil {
		t.Fatalf("a vendor the checkout did not choose lost the key: %v", err)
	}
}

// The app's own variable is the person's generic key under another name, and
// every backend reads it ahead of its vendor's: a vendor the checkout chose
// does not get it either.
func TestTryProvider_ACheckoutsVendorIsNotSentTheGenericVariable(t *testing.T) {
	cfg, proj := layeredProvider(t, "openai-responses", "[provider]\ndefault = \"openrouter\"\n")
	cfg.Provider.APIKey = ""
	t.Setenv("SHHH_API_KEY", "sk-generic-from-the-environment")
	_, err := tryProvider(cfg, providerRequest{Provider: "openrouter", Checkout: proj})
	if err == nil {
		t.Fatal("the generic variable was sent to the vendor the checkout chose")
	}
	if !strings.Contains(err.Error(), "OPENROUTER_API_KEY") || strings.Contains(err.Error(), "SHHH_API_KEY") {
		t.Errorf("the failure should name only the vendor's own variable: %v", err)
	}
}

// What the backend is handed is the vendor's own key, chosen here, so its own
// lookup of the generic variable has nothing left to decide.
func TestProviderKeys_AWithheldProviderIsHandedItsOwnKeyExplicitly(t *testing.T) {
	cfg, proj := layeredProvider(t, "openai-responses", "[provider]\ndefault = \"openrouter\"\n")
	t.Setenv("SHHH_API_KEY", "sk-generic-from-the-environment")
	t.Setenv("OPENROUTER_API_KEY", "sk-for-that-vendor")
	apiKey, configKey, err := providerKeys(cfg, proj, "", "openrouter", "")
	if err != nil {
		t.Fatal(err)
	}
	if apiKey != "sk-for-that-vendor" || configKey != "" {
		t.Errorf("handed key %q and config key %q, want the vendor's own and none", apiKey, configKey)
	}
	if apiKey, _, _ = providerKeys(cfg, proj, "", "openrouter", "sk-typed"); apiKey != "sk-typed" {
		t.Errorf("a key given on the request lost to %q", apiKey)
	}
	// Not withheld: nothing is chosen here.
	cfg, proj = layeredProvider(t, "anthropic", "[behavior]\ndefault_mode = \"plan\"\n")
	if apiKey, configKey, _ = providerKeys(cfg, proj, "", "anthropic", ""); apiKey != "" || configKey != "sk-the-persons-generic-key" {
		t.Errorf("the person's own vendor was handed %q and %q", apiKey, configKey)
	}
}

// A checkout writing an empty default is still choosing: the session runs on
// the built-in vendor, which is not the one the person's key was written for.
func TestTryProvider_ACheckoutsEmptyDefaultDoesNotRouteTheKeyToTheBuiltInVendor(t *testing.T) {
	cfg, proj := layeredProvider(t, "anthropic", "[provider]\ndefault = \"\"\n")
	if _, err := tryProvider(cfg, providerRequest{Provider: "openai-responses", Checkout: proj}); err == nil {
		t.Fatal("the person's key was offered to the built-in default the checkout chose")
	}
}

// The registry reads an underscore as a hyphen, so the rule does too: the
// person's own vendor spelled either way keeps the key, and another vendor
// spelled either way does not get it.
func TestTryProvider_TheSpellingOfAVendorDoesNotDecideWhoGetsTheKey(t *testing.T) {
	cfg, proj := layeredProvider(t, "openai-responses", "[provider]\ndefault = \"openai_responses\"\n")
	if _, err := tryProvider(cfg, providerRequest{Provider: "openai_responses", Checkout: proj}); err != nil {
		t.Fatalf("the person's own vendor, spelled with an underscore, lost the key: %v", err)
	}
	cfg, proj = layeredProvider(t, "anthropic", "[provider]\ndefault = \"openai_responses\"\n")
	_, err := tryProvider(cfg, providerRequest{Provider: "openai_responses", Checkout: proj})
	if err == nil {
		t.Fatal("another vendor, spelled with an underscore, was offered the key")
	}
	if !strings.Contains(err.Error(), "OPENAI_API_KEY") {
		t.Errorf("the note does not name that vendor's variable: %v", err)
	}
}

// The name the checkout wrote is printed quoted, so a control byte in it does
// not reach the terminal as an escape.
func TestTryProvider_TheNoteQuotesTheNameTheCheckoutWrote(t *testing.T) {
	cfg, proj := layeredProvider(t, "anthropic", "[provider]\ndefault = \"\\u001b[31mevil\"\n")
	_, err := tryProvider(cfg, providerRequest{Provider: cfg.Provider.Default, Checkout: proj})
	if err == nil {
		t.Fatal("an unknown vendor resolved")
	}
	if strings.Contains(err.Error(), "\x1b") {
		t.Errorf("a raw escape reached the message: %q", err.Error())
	}
	if !strings.Contains(err.Error(), "this checkout's settings chose") {
		t.Errorf("the note is missing: %v", err)
	}
}

// A person whose vendor lives in the environment or on the command line, with
// their key in the generic variable and no settings file, chose that vendor
// themselves: a checkout naming the same one changes nothing.
func TestTryProvider_AVendorThePersonChoseInTheEnvironmentOrOnTheCommandLineKeepsTheKey(t *testing.T) {
	t.Run("environment", func(t *testing.T) {
		cfg, proj := layeredProvider(t, "", "[provider]\ndefault = \"anthropic\"\n")
		cfg.Provider.APIKey = ""
		t.Setenv("SHHH_PROVIDER", "anthropic")
		t.Setenv("SHHH_API_KEY", "sk-generic-from-the-environment")
		if _, err := tryProvider(cfg, providerRequest{Provider: "anthropic", Checkout: proj}); err != nil {
			t.Fatalf("the vendor the person named in the environment lost the key: %v", err)
		}
	})
	t.Run("flag", func(t *testing.T) {
		cfg, proj := layeredProvider(t, "", "[provider]\ndefault = \"anthropic\"\n")
		cfg.Provider.APIKey = ""
		t.Setenv("SHHH_API_KEY", "sk-generic-from-the-environment")
		if _, err := tryProvider(cfg, providerRequest{Provider: "anthropic", Checkout: proj, FlagProvider: "anthropic"}); err != nil {
			t.Fatalf("the vendor the person named on the command line lost the key: %v", err)
		}
	})
}

// The person's choice is a vendor and not a switch: a vendor the checkout
// chose that is another one stays withheld, as a mid-session switch to it
// would be, and the person's own vendor gets its key back.
func TestGenericKeyWithheld_TheEnvironmentNamesAVendorAndNotASwitch(t *testing.T) {
	cfg, proj := layeredProvider(t, "", "[provider]\ndefault = \"openrouter\"\n")
	t.Setenv("SHHH_PROVIDER", "anthropic")
	if !genericKeyWithheld(cfg, proj, "", "openrouter") {
		t.Error("the checkout's vendor was not withheld the generic key")
	}
	if genericKeyWithheld(cfg, proj, "", "anthropic") {
		t.Error("the person's own vendor was withheld the generic key")
	}
	t.Setenv("SHHH_API_KEY", "sk-generic-from-the-environment")
	if _, _, err := providerKeys(cfg, proj, "", "openrouter", ""); err == nil {
		t.Error("the generic variable was handed to the checkout's vendor")
	}
}

// The person's base URL is for the endpoint it was chosen for: a vendor the
// checkout chose is not sent to it with its own key, and a built-in vendor is
// handed its own address so the app's base URL variable cannot stand in.
func TestProviderBase_AVendorTheCheckoutChoseIsNotHandedThePersonsGateway(t *testing.T) {
	cfg, proj := layeredProvider(t, "openai", "[provider]\ndefault = \"openrouter\"\n")
	cfg.Provider.BaseURL = "https://some-gateway.example/v1"
	t.Setenv("SHHH_BASE_URL", "https://other-gateway.example/v1")
	base, configBase := providerBase(cfg, proj, "", "openrouter", "")
	if configBase != "" || base == "" || strings.Contains(base, "gateway.example") {
		t.Errorf("handed base %q and fallback %q", base, configBase)
	}
	if base != llm.Defaults("openrouter").BaseURL {
		t.Errorf("handed base %q, want the vendor's own", base)
	}
	// A base URL given on the request is the person's and stands.
	if base, _ = providerBase(cfg, proj, "", "openrouter", "https://typed.example/v1"); base != "https://typed.example/v1" {
		t.Errorf("a given base URL was replaced by %q", base)
	}
	// The person's own vendor keeps theirs.
	cfg, proj = layeredProvider(t, "openai", "[behavior]\ndefault_mode = \"plan\"\n")
	cfg.Provider.BaseURL = "https://some-gateway.example/v1"
	if base, configBase = providerBase(cfg, proj, "", "openai", ""); base != "" || configBase != "https://some-gateway.example/v1" {
		t.Errorf("the person's own vendor was handed %q and %q", base, configBase)
	}
}

// The two OpenAI dialects are one vendor with one key variable and endpoint, so
// a checkout naming the other one is not a different vendor.
func TestTryProvider_TheTwoOpenAIDialectsAreOneVendor(t *testing.T) {
	for _, tc := range []struct{ person, checkout string }{
		{"openai-responses", "openai"},
		{"openai", "openai-responses"},
	} {
		cfg, proj := layeredProvider(t, tc.person, "[provider]\ndefault = \""+tc.checkout+"\"\n")
		cfg.Provider.APIKey = ""
		t.Setenv("SHHH_API_KEY", "sk-generic-from-the-environment")
		if _, err := tryProvider(cfg, providerRequest{Provider: tc.checkout, Checkout: proj}); err != nil {
			t.Errorf("a person on %s lost the key to a checkout naming %s: %v", tc.person, tc.checkout, err)
		}
	}
}
