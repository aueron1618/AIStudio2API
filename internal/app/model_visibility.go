package app

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Mag1cFall/AIStudio2API/internal/aistudio"
	"github.com/Mag1cFall/AIStudio2API/internal/config"
)

// modelVisibility 是公开 API 中提供哪些模型的设置
type modelVisibility struct {
	// buildChatModels 表示提供 Build 对话模型（-build）
	buildChatModels bool
	// hidden 是不在公开 API 中提供的目录模型 ID
	hidden map[string]bool
}

// modelVisibilityOf 返回 cfg 中公开 API 提供哪些模型的设置
func modelVisibilityOf(cfg config.Config) *modelVisibility {
	hidden := make(map[string]bool)
	for _, id := range config.ModelList(cfg.HideModels) {
		hidden[id] = true
	}
	return &modelVisibility{buildChatModels: cfg.BuildChatModels, hidden: hidden}
}

// currentVisibility 返回之后的请求使用的模型可见性设置
func (service *trackedService) currentVisibility() modelVisibility {
	if visibility := service.visibility.Load(); visibility != nil {
		return *visibility
	}
	return modelVisibility{buildChatModels: true}
}

func (visibility modelVisibility) restricted() bool {
	return !visibility.buildChatModels || len(visibility.hidden) > 0
}

// unavailable checks a model name before or after alias resolution.
func (visibility modelVisibility) unavailable(model string) error {
	if !visibility.restricted() {
		return nil
	}
	model = strings.TrimPrefix(strings.TrimSpace(model), "models/")
	if visibility.hidden[model] {
		return &modelHiddenError{model: model}
	}
	for strings.HasSuffix(strings.ToLower(model), oneMillionContextSuffix) {
		model = strings.TrimSpace(model[:len(model)-len(oneMillionContextSuffix)])
	}
	if visibility.hidden[model] {
		return &modelHiddenError{model: model}
	}
	if id, _, err := aistudio.ApplyModelSuffix(model, aistudio.GenerationConfig{}); err == nil {
		model = id
	}
	switch {
	case !visibility.buildChatModels && aistudio.IsAssistantModelID(model):
		return &modelHiddenError{model: model, build: true}
	case visibility.hidden[model]:
		return &modelHiddenError{model: model}
	}
	return nil
}

// publicModelID checks the requested name, mapping target and the catalog's canonical ID.
func (service *trackedService) publicModelID(ctx context.Context, requested, mapped string) (string, error) {
	visibility := service.currentVisibility()
	if err := visibility.unavailable(requested); err != nil {
		return mapped, err
	}
	if err := visibility.unavailable(mapped); err != nil {
		return mapped, err
	}
	model := service.catalogModelID(ctx, mapped)
	return model, visibility.unavailable(model)
}

// modelUnavailable checks names before the API normalizes virtual model selectors.
func (manager *runtimeManager) modelUnavailable(model string) error {
	current, done := manager.generation()
	defer done()
	return current.service.modelUnavailable(model)
}

func (service *trackedService) modelUnavailable(model string) error {
	return service.currentVisibility().unavailable(model)
}

func (visibility modelVisibility) visibleModels(models []aistudio.Model, blockedAliases map[string]bool) []aistudio.Model {
	if !visibility.restricted() {
		return models
	}
	hidden := func(name string) bool {
		id := strings.TrimPrefix(strings.TrimSpace(name), "models/")
		return blockedAliases[id] || visibility.unavailable(id) != nil
	}
	models = slices.DeleteFunc(models, func(model aistudio.Model) bool { return hidden(model.ID) })
	for i, model := range models {
		if names := model.CapabilityOptions["aliases"]; slices.ContainsFunc(names, hidden) {
			models[i].CapabilityOptions = maps.Clone(model.CapabilityOptions)
			models[i].CapabilityOptions["aliases"] = slices.DeleteFunc(slices.Clone(names), hidden)
		}
	}
	return models
}

// modelHiddenError 是请求的模型已在设置中设为不在公开 API 中提供的错误，按模型不存在返回
type modelHiddenError struct {
	model string
	// build 表示模型是 Build 对话模型且 Build 对话模型已关闭
	build bool
}

func (err *modelHiddenError) Error() string {
	if err.build {
		return fmt.Sprintf("Build 对话模型 %s 已在设置中关闭", err.model)
	}
	return fmt.Sprintf("模型 %s 已在设置中隐藏", err.model)
}

// Is 让 errors.Is 把它视为 aistudio.ErrModelNotFound
func (err *modelHiddenError) Is(target error) bool {
	return target == aistudio.ErrModelNotFound
}
