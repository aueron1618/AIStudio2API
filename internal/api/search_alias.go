package api

import (
	"maps"
	"slices"
	"strings"

	"github.com/Mag1cFall/AIStudio2API/internal/aistudio"
)

// searchSettings 返回生成服务当前生效的搜索设置
func (s *server) searchSettings() (modelAliases, googleSearch bool) {
	if s.config.SearchSettings == nil {
		return true, false
	}
	return s.config.SearchSettings()
}

// searchModels 按当前设置生成搜索模型目录
func (s *server) searchModels(models []aistudio.Model) []aistudio.Model {
	aliases, _ := s.searchSettings()
	if aliases {
		return s.filterPublicModels(aistudio.ModelsWithSearchAliases(models), true)
	}
	return models
}

// prepareSearch 按当前设置解析搜索型号并启用搜索工具
func (s *server) prepareSearch(request aistudio.GenerateRequest) (aistudio.GenerateRequest, error) {
	aliases, search := s.searchSettings()
	if err := s.checkPublicModel(request.Model, aliases); err != nil {
		return request, err
	}
	return aistudio.ResolveSearchGenerateRequest(request, aliases, search), nil
}

// checkPublicModel tests both virtual selectors and the IDs they wrap before normalizing them.
func (s *server) checkPublicModel(model string, searchAliases bool) error {
	check := s.config.ModelUnavailable
	if check == nil {
		return nil
	}
	id := strings.TrimPrefix(strings.TrimSpace(model), "models/")
	if err := check(id); err != nil {
		return err
	}
	if base, prefixed := strings.CutPrefix(id, antiTruncationModelPrefix); prefixed {
		if err := check(base); err != nil {
			return err
		}
	}
	if searchAliases {
		if base, search := aistudio.ResolveSearchModelAlias(id); search {
			return s.checkPublicModel(base, false)
		}
	}
	return nil
}

func (s *server) filterPublicModels(models []aistudio.Model, searchAliases bool) []aistudio.Model {
	if s.config.ModelUnavailable == nil {
		return models
	}
	unavailable := func(id string) bool { return s.checkPublicModel(id, searchAliases) != nil }
	visible := make([]aistudio.Model, 0, len(models))
	for _, model := range models {
		if unavailable(model.ID) {
			continue
		}
		aliases := model.CapabilityOptions["aliases"]
		if slices.ContainsFunc(aliases, unavailable) {
			model.CapabilityOptions = maps.Clone(model.CapabilityOptions)
			model.CapabilityOptions["aliases"] = slices.DeleteFunc(slices.Clone(aliases), unavailable)
		}
		visible = append(visible, model)
	}
	return visible
}
