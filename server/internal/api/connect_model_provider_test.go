package api

import (
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// 保存个人模型会替换整行 llm-pi-ai.config。企业路由必须由 insert 单独声明，
// 并且与旧宿主使用的字典具有相同的凭据引用、模型和请求参数。
func TestConnectModelsWithPersonalProviders(t *testing.T) {
	var patch strings.Builder
	writeConnectModels(&patch, "https://ee.example.org", "1.2.3", "company-chat", []connectModel{
		{Name: "company-vision", Input: []string{"text", "image"}},
		{Name: "company-chat", Input: []string{"text"}},
	})
	type entry struct {
		ID, Name, Disabled string
		Config             map[string]any
		Insert             []entry
	}
	var patches []entry
	if err := yaml.Unmarshal([]byte(patch.String()), &patches); err != nil {
		t.Fatal(err)
	}
	var legacy, row, defaults entry
	for _, p := range patches {
		switch p.ID {
		case "llm-pi-ai":
			legacy = p
		case "agent-default-model":
			defaults = p
		}
		for _, r := range p.Insert {
			if r.ID == "llm-pi-ai-dsh-ee" {
				if row.ID != "" {
					t.Fatal("duplicate enterprise model provider")
				}
				row = r
			}
		}
	}
	if defaults.Config["provider"] != "dsh-ee" || defaults.Config["model"] != "company-chat" {
		t.Fatal("lost the enterprise default")
	}
	if row.Name != "@deepseek-ai/dsh-llm-pi-ai/provider" || row.Disabled != connectProviderUnavailable {
		t.Fatal("enterprise provider must have its own row and check host support")
	}
	if row.Config["provider"] != "dsh-ee" || row.Config["displayName"] != "企业模型 (dsh-ee)" {
		t.Fatal("missing enterprise provider identity")
	}
	providers, _ := legacy.Config["providers"].(map[string]any)
	models, _ := row.Config["models"].([]any)
	delete(row.Config, "provider")
	delete(row.Config, "displayName")
	if len(models) != 2 || !reflect.DeepEqual(providers["dsh-ee"], row.Config) || row.Config["apiKeyEnv"] != "DSHEE_TOKEN" || row.Config["baseURL"] != "https://ee.example.org/v1" {
		t.Fatal("independent and legacy routes must have identical model, credential, header and gateway settings")
	}
}

func TestConnectModelsWithoutCatalog(t *testing.T) {
	var patch strings.Builder
	writeConnectModels(&patch, "https://ee.example.org", "1.2.3", "retired", nil)
	if patch.Len() != 0 {
		t.Fatal("a disabled or empty catalog must not install a provider or override defaults")
	}
	writeConnectModels(&patch, "https://ee.example.org", "1.2.3", "retired", []connectModel{{Name: "chat", Input: []string{"text"}}})
	if !strings.HasSuffix(patch.String(), "    model: 'chat'\n") {
		t.Fatal("missing default should fall back to first available model")
	}
}
