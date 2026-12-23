package aistudio

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// questionToolParameters 表示支持文字或对象选项的问题工具
const questionToolParameters = `{"type":"object","properties":{"questions":{"type":"array","items":{"type":"object","properties":{"multiSelect":{"type":"boolean"},"options":{"type":"array","items":{"anyOf":[{"type":"string"},{"type":"object","properties":{"description":{"type":"string"},"label":{"type":"string"}},"required":["label"]}]}},"question":{"type":"string"}},"required":["question","options"]}}},"required":["questions"]}`

// TestToolSchemaMixedOptions 验证复杂问题工具保持原始声明且直接使用 Playground
func TestToolSchemaMixedOptions(t *testing.T) {
	declaration := FunctionDeclaration{Name: "asktool", Parameters: json.RawMessage(questionToolParameters)}
	before, _ := json.Marshal(declaration)
	wire, err := encodeFunctionDeclaration(declaration)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := json.Marshal(declaration)
	if string(before) != string(after) {
		t.Fatal("原始工具声明发生变化")
	}
	normalized, err := normalizeFunctionParameters(declaration.Parameters)
	if err != nil || !strings.Contains(wire[1].(string), string(normalized)) || schemaWireNeedsBuild(wire[2].([]any)) {
		t.Fatalf("完整约束或可发送的参数结构缺失: %#v", wire)
	}
	request := GenerateRequest{Tools: Tools{Functions: []FunctionDeclaration{declaration}}}
	if RequestNeedsBuild(request) {
		t.Fatal("工具声明触发 Build 分流")
	}
	request.Config.ResponseSchema = json.RawMessage(`{"type":"object","properties":{"value":{}}}`)
	if !RequestNeedsBuild(request) {
		t.Fatal("结构化输出的原生通道选择丢失")
	}
}

// TestToolSchemaUnionBranches 验证联合分支与首个数组元素类型保留
func TestToolSchemaUnionBranches(t *testing.T) {
	for _, test := range []struct {
		name, schema string
		index        int
	}{
		{"string object", `{"anyOf":[{"type":"string","minLength":2},{"type":"object","properties":{"label":{"type":"string"}},"required":["label"]}]}`, 17},
		{"object string", `{"anyOf":[{"type":"object","properties":{"label":{"type":"string"}},"required":["label"]},{"type":"string"}]}`, 17},
		{"overlapping oneOf", `{"oneOf":[{"type":"string"},{"type":"string","minLength":3},{"type":"object"}]}`, 16},
		{"array first", `{"anyOf":[{"type":"array","items":{"type":"integer"},"minItems":1},{"type":"string"}]}`, 17},
	} {
		t.Run(test.name, func(t *testing.T) {
			wire, err := encodeFunctionDeclaration(FunctionDeclaration{Name: "pick", Parameters: json.RawMessage(test.schema)})
			if err != nil {
				t.Fatal(err)
			}
			parameters := wire[2].([]any)
			var original map[string][]json.RawMessage
			_ = json.Unmarshal([]byte(test.schema), &original)
			key := "anyOf"
			if test.index == 16 {
				key = "oneOf"
			}
			actual := parameters[test.index].([]any)
			if len(actual) != len(original[key]) {
				t.Fatal("联合分支数量变化")
			}
			for index, branch := range original[key] {
				expected, err := encodeJSONSchema(branch)
				if err != nil || !reflect.DeepEqual(actual[index], expected) {
					t.Fatalf("联合分支 %d 变化: %#v, %v", index, actual[index], err)
				}
			}
			if test.name == "array first" && parameters[5].([]any)[0] != int64(3) {
				t.Fatal("数组元素类型变化")
			}
		})
	}
}

// TestToolSchemaOpenNodes 验证开放、引用与组合节点携带完整原始约束
func TestToolSchemaOpenNodes(t *testing.T) {
	for _, raw := range []string{
		`{"type":"object","properties":{"value":true}}`,
		`{"type":"array"}`,
		`{"anyOf":[{},{"type":"string"}]}`,
		`{"anyOf":[{"type":"array"},{"type":"string"}]}`,
		`{"anyOf":[{"type":"string"},{"type":"object"}],"not":{"type":"string"}}`,
		`{"type":"object","properties":{"value":{"const":7}}}`,
		`{"type":"object","properties":{"value":{"const":null}}}`,
		`{"type":"object","properties":{"value":{"$ref":"#/$defs/item"}},"$defs":{"item":{"type":"string"}}}`,
	} {
		t.Run(raw, func(t *testing.T) {
			wire, err := encodeFunctionDeclaration(FunctionDeclaration{Name: "pick", Parameters: json.RawMessage(raw)})
			if err != nil {
				t.Fatal(err)
			}
			normalized, err := normalizeFunctionParameters(json.RawMessage(raw))
			if err != nil || !strings.Contains(wire[1].(string), string(normalized)) || schemaWireNeedsBuild(wire[2].([]any)) {
				t.Fatalf("约束或参数结构缺失: %#v", wire)
			}
		})
	}
}

// TestToolSchemaKeepsFileTools 验证问题工具与文件工具共同编码时保留普通声明
func TestToolSchemaKeepsFileTools(t *testing.T) {
	tools := Tools{Functions: []FunctionDeclaration{
		{Name: "Read", Parameters: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}},"required":["path"]}`)},
		{Name: "asktool", Parameters: json.RawMessage(questionToolParameters)},
		{Name: "Write", Parameters: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"},"content":{"type":"string"}},"required":["path","content"]}`)},
	}}
	before, _ := json.Marshal(tools)
	wire, _, err := encodeRequestedToolsWithNames(tools, nil)
	if err != nil {
		t.Fatal(err)
	}
	declarations := wire[0].([]any)[1].([]any)
	for _, index := range []int{0, 2} {
		expected, err := encodeFunctionDeclaration(tools.Functions[index])
		if err != nil || !reflect.DeepEqual(declarations[index], expected) {
			t.Fatalf("文件工具 %d 变化", index)
		}
	}
	after, _ := json.Marshal(tools)
	if string(before) != string(after) {
		t.Fatal("原始工具集发生变化")
	}
}

func TestToolSchemaLongNameCollision(t *testing.T) {
	long := strings.Repeat("a", 64)
	short := wireFunctionName(long)
	for _, names := range [][]string{{long, short}, {short, long}} {
		tools := Tools{Functions: []FunctionDeclaration{{Name: names[0]}, {Name: names[1]}}}
		if _, _, err := encodeRequestedToolsWithNames(tools, nil); err == nil {
			t.Fatal("ambiguous wire function names were accepted")
		}
		toWire, toOrig := buildFunctionNameMap(tools.Functions)
		if toWire[long] == toWire[short] || toWire[short] != short || toOrig[toWire[long]] != long {
			t.Fatalf("collision was not disambiguated: wire=%v originals=%v", toWire, toOrig)
		}
		if _, _, err := encodeRequestedToolsWithNames(tools, toWire); err != nil {
			t.Fatal(err)
		}
		if _, err := EncodeCountTokensRequest(TokenCountRequest{Model: "test", Tools: tools, Contents: []Content{{Role: RoleUser, Parts: []Part{{Text: "run"}}}}}); err != nil {
			t.Fatalf("token count rejected disambiguated names: %v", err)
		}
	}
}

func TestRequiredToolPromptUsesCollisionSafeNames(t *testing.T) {
	long := strings.Repeat("a", 64)
	short := wireFunctionName(long)
	userSystem := "User instruction." + requiredToolsLine([]string{long, short})
	request := GenerateRequest{System: []string{userSystem}, Tools: Tools{
		Functions:  []FunctionDeclaration{{Name: long}, {Name: short}},
		ToolConfig: ToolConfig{Mode: "required"},
	}}
	prepared, _, err := prepareToolRequest(request, false)
	if err != nil {
		t.Fatal(err)
	}
	toWire, _ := buildFunctionNameMap(prepared.Tools.Functions)
	system := prepared.systemWithFunctionNames(toWire)
	want := userSystem + requiredToolsLine([]string{toWire[long], short})
	if len(system) != 1 || system[0] != want || request.System[0] != userSystem || prepared.System[0] != userSystem+requiredToolsLine([]string{long, short}) {
		t.Fatalf("required tools changed user instructions or lost collision mapping: %q", system)
	}
}

// TestToolSchemaLongFunctionNames 验证超过 63 字符的函数名以不超过 63 字符的同一名称声明与回传历史，上游调用以原名交给客户端
func TestToolSchemaLongFunctionNames(t *testing.T) {
	prefix := "mcp__codex_apps__codex_document_control___execute_document_"
	names := []string{prefix + "command", prefix + "commands", "Read"}
	functions := make([]FunctionDeclaration, 0, len(names))
	for _, name := range names {
		functions = append(functions, FunctionDeclaration{Name: name, Parameters: json.RawMessage(`{"type":"object"}`)})
	}
	wire, _, err := encodeRequestedToolsWithNames(Tools{Functions: functions}, nil)
	if err != nil {
		t.Fatal(err)
	}
	sent := make([]string, 0, len(names))
	for _, declaration := range wire[0].([]any)[1].([]any) {
		sent = append(sent, declaration.([]any)[0].(string))
	}
	if len(sent[0]) > 63 || len(sent[1]) > 63 || sent[0] == sent[1] || sent[2] != "Read" {
		t.Fatalf("声明的函数名 %q", sent)
	}
	contents, err := encodeContents([]Content{
		{Role: RoleUser, Parts: []Part{{Text: "run"}}},
		{Role: RoleAssistant, Parts: []Part{{FunctionCall: &FunctionCall{ID: "call-1", Name: names[0], Arguments: json.RawMessage(`{}`)}}}},
		{Role: RoleUser, Parts: []Part{{FunctionResult: &FunctionResult{ID: "call-1", Name: names[0], Content: json.RawMessage(`{"ok":true}`)}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	history, _ := json.Marshal(contents)
	if strings.Count(string(history), `"`+sent[0]+`"`) != 2 || strings.Contains(string(history), names[0]) {
		t.Fatalf("历史中的函数名与声明不一致: %s", history)
	}
	var received []string
	_, originals := buildFunctionNameMap(functions)
	emit := restoreFunctionNamesMap(originals, func(event Event) error {
		received = append(received, event.FunctionCall.Name)
		return nil
	})
	for _, name := range sent {
		if err := emit(Event{Kind: EventToolCall, FunctionCall: &FunctionCall{Name: name}}); err != nil {
			t.Fatal(err)
		}
	}
	if !reflect.DeepEqual(received, names) {
		t.Fatalf("回传的函数名 %q", received)
	}
}
