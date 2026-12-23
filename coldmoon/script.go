package coldmoon

import (
	"fmt"
)

type ScriptRecord struct {
	ScriptOrModule
	Realm          *Realm
	ECMAScriptCode *Script
	Static         ScriptStaticSemantics
	TypeInfo       *tsTypeInfo
	LoadedModules  map[string]ModuleRecord
	HostDefined    *HostDefined
}

func (s *ScriptRecord) _scriptOrModule() {}
func (s *ScriptRecord) ToReferrer() ImportedModuleReferrer {
	return ImportedModuleReferrer{
		Script: s,
		Module: nil,
		Realm:  nil,
	}
}

// ParseScript
// 16.1.5
func ParseScript(sourceText string, realm *Realm, hostDefined *HostDefined) *ScriptRecord {
	fileName := "file.js"
	baseDir := ""
	syntax := SyntaxJS
	if hostDefined != nil {
		if hostDefined.FileName != "" {
			fileName = hostDefined.FileName
		}
		baseDir = hostDefined.BaseDir
		syntax = hostDefined.Syntax
	}
	return parseScript(sourceText, realm, hostDefined, ParserContext{
		FileName:    fileName,
		BaseDir:     baseDir,
		Syntax:      syntax,
		RetainTypes: syntax == SyntaxTS,
	})
}

func parseScript(sourceText string, realm *Realm, hostDefined *HostDefined, context ParserContext) *ScriptRecord {
	parser := NewParser(sourceText, context)
	script := parser.Parse()

	s := &ScriptRecord{
		Realm:          realm,
		HostDefined:    hostDefined,
		ECMAScriptCode: script,
		Static:         (StaticSemantics{}).AnalyzeScript(script),
		TypeInfo:       parser.typeInfo,
		LoadedModules:  make(map[string]ModuleRecord),
	}

	if Debug.PrintAST {
		fmt.Println("AST: ", s.ECMAScriptCode.String())
	}
	return s
}

// 16.1.6
func (s *ScriptRecord) Evaluate() Value {
	result := s.evaluateCompletion()
	if result.IsError() {
		return result.Error()
	}
	return result.Data()
}

func (s *ScriptRecord) evaluateCompletion() CompletionValue {
	agent := s.Realm.Agent

	globalEnv := s.Realm.GlobalEnv
	scriptContext := &ExecutionContext{
		Function:       nil,
		Realm:          s.Realm,
		ScriptOrModule: s,
		ch:             make(chan struct{}),
		ECMAScriptCode: &ExecutionContextAdditionalState{
			LexicalEnvironment: globalEnv,
			PrivateEnvironment: nil,
		},
	}
	scope := agent.enterExecutionContext(scriptContext)
	defer scope.Leave()

	return s.evaluateInCurrentContext()
}

func (s *ScriptRecord) evaluateInCurrentContext() CompletionValue {
	agent := s.Realm.Agent
	context := agent.RunningExecutionContext()
	Assert(context.ECMAScriptCode != nil)
	lexicalEnv := context.ECMAScriptCode.LexicalEnvironment
	hasDeclared := func(name string) bool {
		if globalEnv, ok := lexicalEnv.(*GlobalEnvironment); ok {
			return globalEnv.HasLexicalDeclaration(name)
		}
		return lexicalEnv.HasBinding(name)
	}
	lexicalNames := make(map[IdentifierName]bool)
	for _, declaration := range s.Static.LexicalDeclarations {
		for _, name := range declaration.BoundNames() {
			if lexicalNames[name] || hasDeclared(string(name)) {
				var completion CompletionValue
				return completion.ThrowError(agent, SyntaxError, fmt.Sprintf("Identifier %q has already been declared", name))
			}
			lexicalNames[name] = true
		}
	}
	for _, declaration := range s.Static.HoistableDeclarations {
		for _, name := range declaration.BoundNames() {
			if lexicalNames[name] || hasDeclared(string(name)) {
				var completion CompletionValue
				return completion.ThrowError(agent, SyntaxError, fmt.Sprintf("Identifier %q has already been declared", name))
			}
		}
	}

	for _, declaration := range s.Static.LexicalDeclarations {
		switch declaration := declaration.(type) {
		case *LexicalDeclaration:
			for _, name := range declaration.BoundNames() {
				if declaration.IsConstantDeclaration() {
					lexicalEnv.CreateImmutableBinding(name, true)
				} else {
					lexicalEnv.CreateMutableBinding(name, false)
				}
			}
		case *ClassDeclaration:
			for _, name := range declaration.BoundNames() {
				lexicalEnv.CreateMutableBinding(name, false)
			}
		}
	}

	privateEnv := context.ECMAScriptCode.PrivateEnvironment
	instantiatedFunctions := make(map[string]bool)
	for i := len(s.Static.HoistableDeclarations) - 1; i >= 0; i-- {
		declaration := s.Static.HoistableDeclarations[i]
		name, function := instantiateHoistableDeclaration(agent, declaration, lexicalEnv, privateEnv)
		if instantiatedFunctions[name] {
			continue
		}
		instantiatedFunctions[name] = true
		lexicalEnv.CreateMutableBinding(name, false)
		lexicalEnv.InitializeBinding(name, function.ToValue())
	}

	if agent.engineConfig.Mode != EngineAST {
		if result, handled := executeScriptAccelerated(agent, s, lexicalEnv); handled {
			return result
		}
	}

	return RunNode(agent, s.ECMAScriptCode)
}
