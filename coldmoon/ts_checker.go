package coldmoon

import (
	"fmt"
	"math"
	"path"
	"strconv"
	"strings"
)

// tsTypeSession stores persistent top-level script bindings for multi-submission
// TypeScript sessions (such as the TS REPL) inside one Realm.
type tsTypeSession struct {
	env *tsTypeEnv
}

func newTSTypeSession() *tsTypeSession {
	return &tsTypeSession{
		env: newTSTypeEnv(newTSBuiltinEnv()),
	}
}

func (s *tsTypeSession) cloneEnv() *tsTypeEnv {
	if s == nil || s.env == nil {
		return newTSTypeEnv(newTSBuiltinEnv())
	}
	return s.env.cloneShallow()
}

type tsModuleExports struct {
	Values       map[string]tsType
	Types        map[string]tsType
	DefaultValue tsType
	DefaultType  tsType
}

func newTSModuleExports() *tsModuleExports {
	return &tsModuleExports{
		Values: make(map[string]tsType),
		Types:  make(map[string]tsType),
	}
}

type tsFunctionCheckContext struct {
	expectedReturn tsType
	inferredReturn []tsType
	isAsync        bool
	isGenerator    bool
	isConstructor  bool
	thisType       tsType
	predicate      *tsPredicateInfo
}

type tsChecker struct {
	source           Source
	info             *tsTypeInfo
	realm            *Realm
	diagnostics      []*Diagnostic
	nextID           int
	fnStack          []*tsFunctionCheckContext
	classStack       []*tsObject
	moduleCache      map[string]*tsModuleExports
	checkingModules  map[string]bool
	currentExportMap *tsModuleExports
	// activeConstContext tells object/array/literal inference to produce deep readonly literals (`as const`).
	activeConstContext bool
	// suppressUnresolved silences premature unknown-type/name diagnostics during
	// Phase A module pre-hoisting (before imports are resolved in Phase B).
	suppressUnresolved bool
}

func newTSChecker(source Source, info *tsTypeInfo, realm *Realm) *tsChecker {
	return &tsChecker{
		source:          source,
		info:            info,
		realm:           realm,
		nextID:          1,
		moduleCache:     make(map[string]*tsModuleExports),
		checkingModules: make(map[string]bool),
	}
}

func (c *tsChecker) allocID() int {
	id := c.nextID
	c.nextID++
	return id
}

func (c *tsChecker) reportError(span tsSpan, message string) {
	startPos, sourceLine := sourcePosition(c.source.Text, span.Start)
	endPos, _ := sourcePosition(c.source.Text, max(span.End, span.Start))
	c.diagnostics = append(c.diagnostics, &Diagnostic{
		Category:   DiagnosticType,
		ErrorName:  "TypeError",
		Message:    message,
		SourceName: c.source.Name,
		SourceLine: sourceLine,
		Span: &SourceSpan{
			Start: startPos,
			End:   endPos,
		},
	})
}

func (c *tsChecker) reportNodeError(node any, message string) {
	span := tsSpan{}
	if c.info != nil {
		if s, ok := c.info.spanOf(node); ok {
			span = s
		}
	}
	c.reportError(span, message)
}

func (c *tsChecker) firstDiagnostic() *Diagnostic {
	if len(c.diagnostics) == 0 {
		return nil
	}
	return c.diagnostics[0]
}

// checkTypeScriptScript runs Coldmoon's built-in static type checker on a
// parsed TypeScript ScriptRecord and returns the first diagnostic along with
// the resulting environment (committed to realm.tsSession after execution).
func checkTypeScriptScript(source Source, script *ScriptRecord, realm *Realm) (*Diagnostic, *tsTypeEnv) {
	diags, env := checkTypeScriptScriptAll(source, script, realm)
	if len(diags) == 0 {
		return nil, env
	}
	return diags[0], env
}

// checkTypeScriptScriptAll runs Coldmoon's built-in static type checker on a
// parsed TypeScript ScriptRecord and returns all collected diagnostics.
func checkTypeScriptScriptAll(source Source, script *ScriptRecord, realm *Realm) ([]*Diagnostic, *tsTypeEnv) {
	if script == nil || script.ECMAScriptCode == nil {
		return nil, nil
	}
	var env *tsTypeEnv
	if realm != nil && realm.tsSession != nil {
		env = realm.tsSession.cloneEnv()
	} else {
		env = newTSTypeEnv(newTSBuiltinEnv())
	}
	checker := newTSChecker(source, script.TypeInfo, realm)
	checker.checkScopeStatementList(script.ECMAScriptCode, script.ECMAScriptCode.StatementList, env)
	return checker.diagnostics, env
}

// checkTypeScriptModule runs Coldmoon's built-in static type checker on a
// parsed TypeScript SourceTextModule and returns the first diagnostic.
func checkTypeScriptModule(source Source, mod *SourceTextModule, realm *Realm) *Diagnostic {
	diags := checkTypeScriptModuleAll(source, mod, realm)
	if len(diags) == 0 {
		return nil
	}
	return diags[0]
}

// checkTypeScriptModuleAll runs Coldmoon's built-in static type checker on a
// parsed TypeScript SourceTextModule, resolving imported modules when a host
// ModuleLoader is configured on realm, and returns all collected diagnostics.
func checkTypeScriptModuleAll(source Source, mod *SourceTextModule, realm *Realm) []*Diagnostic {
	if mod == nil || mod.ECMAScriptCode == nil {
		return nil
	}
	checker := newTSChecker(source, mod.TypeInfo, realm)
	env := newTSTypeEnv(newTSBuiltinEnv())
	checker.currentExportMap = newTSModuleExports()
	checker.checkModuleBody(mod.ECMAScriptCode, env)
	return checker.diagnostics
}

// MARK: - Module Checking & Cross-Module Resolution

func (c *tsChecker) checkModuleBody(mod *Module, env *tsTypeEnv) *tsModuleExports {
	exports := c.currentExportMap
	if exports == nil {
		exports = newTSModuleExports()
	}
	decls := c.scopeDeclsOf(mod)

	// Collect all top-level statements/declarations (including exported declarations)
	// and identify exported binding names so cyclic imports see hoisted signatures
	// and type declarations before this module finishes resolving its own imports.
	var stmts StatementList
	exportedNames := make(map[string]bool)
	defaultExportName := ""
	for _, item := range mod.ModuleItemList {
		switch mi := item.(type) {
		case *ModuleItemStatementListItem:
			stmts = append(stmts, mi.StatementListItem)
		case *ModuleItemExportDeclaration:
			if mi.Declaration != nil {
				stmts = append(stmts, &StatementListItemDeclaration{Declaration: mi.Declaration})
				for _, n := range moduleDeclarationBoundNames(mi.Declaration) {
					exportedNames[string(n)] = true
				}
			} else if mi.DefaultHoistableDeclaration != nil {
				stmts = append(stmts, &StatementListItemDeclaration{Declaration: mi.DefaultHoistableDeclaration})
				names := moduleDeclarationBoundNames(mi.DefaultHoistableDeclaration)
				if len(names) > 0 {
					defaultExportName = string(names[0])
				}
			} else if mi.DefaultClassDeclaration != nil {
				stmts = append(stmts, &StatementListItemDeclaration{Declaration: mi.DefaultClassDeclaration})
				if mi.DefaultClassDeclaration.IdentifierName != "" {
					defaultExportName = string(mi.DefaultClassDeclaration.IdentifierName)
				}
			}
		}
	}

	// Phase A: Pre-register lazy type/interface placeholders and hoisted function/
	// class/enum/ambient declarations so cyclic module graphs can resolve our
	// exported names before our own imports finish loading.
	prevSuppress := c.suppressUnresolved
	c.suppressUnresolved = true
	c.hoistScopeDeclarations(decls, stmts, env)
	c.publishHoistedModuleExports(decls, exportedNames, defaultExportName, env, exports)
	c.suppressUnresolved = prevSuppress

	// Phase B: Resolve imports (`import type` and runtime `import`).
	if decls != nil {
		for _, imp := range decls.TypeImports {
			modExp := c.resolveImportedModuleExports(imp.ModuleSpecifier, imp.Span, true)
			for _, spec := range imp.Specifiers {
				if modExp == nil {
					env.defineType(spec.LocalName, tsAny)
					continue
				}
				if spec.IsNamespace {
					nsObj := newTSObject("typeof " + spec.LocalName)
					for k, vt := range modExp.Values {
						nsObj.setProp(&tsProp{Name: k, Type: vt, Readonly: true})
					}
					env.defineType(spec.LocalName, nsObj)
					continue
				}
				if spec.IsDefault {
					if modExp.DefaultType != nil {
						env.defineType(spec.LocalName, modExp.DefaultType)
					} else if modExp.DefaultValue != nil {
						env.defineType(spec.LocalName, modExp.DefaultValue)
					} else {
						c.reportError(spec.Span, fmt.Sprintf("module %q has no default export", imp.ModuleSpecifier))
						env.defineType(spec.LocalName, tsAny)
					}
					continue
				}
				if t, ok := modExp.Types[spec.ImportedName]; ok {
					env.defineType(spec.LocalName, t)
				} else if v, ok := modExp.Values[spec.ImportedName]; ok {
					env.defineType(spec.LocalName, v)
				} else {
					c.reportError(spec.Span, fmt.Sprintf("module %q has no exported member %q", imp.ModuleSpecifier, spec.ImportedName))
					env.defineType(spec.LocalName, tsAny)
				}
			}
		}
	}

	for _, item := range mod.ModuleItemList {
		impItem, ok := item.(*ModuleItemImportDeclaration)
		if !ok || impItem.ImportDeclaration == nil || impItem.ImportDeclaration.ImportClause == nil {
			continue
		}
		imp := impItem.ImportDeclaration
		specStr := imp.ModuleSpecifier.Value
		span, _ := c.info.spanOf(imp)
		modExp := c.resolveImportedModuleExports(specStr, span, false)
		clause := imp.ImportClause
		if clause.ImportedDefaultBinding != "" {
			local := string(clause.ImportedDefaultBinding)
			if modExp == nil {
				env.defineValue(local, tsAny, true)
			} else if modExp.DefaultValue != nil {
				env.defineValue(local, modExp.DefaultValue, true)
				if modExp.DefaultType != nil {
					env.defineType(local, modExp.DefaultType)
				}
			} else {
				c.reportError(span, fmt.Sprintf("module %q has no default export", specStr))
				env.defineValue(local, tsAny, true)
			}
		}
		if clause.NamespaceImport != "" {
			local := string(clause.NamespaceImport)
			nsObj := newTSObject(local)
			if modExp != nil {
				for _, k := range sortedMapKeys(modExp.Values) {
					nsObj.setProp(&tsProp{Name: k, Type: modExp.Values[k], Readonly: true})
				}
				if modExp.DefaultValue != nil {
					nsObj.setProp(&tsProp{Name: "default", Type: modExp.DefaultValue, Readonly: true})
				}
			} else {
				nsObj.StringIndex = &tsIndexSig{ValueType: tsAny, Readonly: true}
			}
			env.defineValue(local, nsObj, true)
		}
		if clause.NamedImports != nil {
			for _, spec := range clause.NamedImports.Items {
				imported := string(spec.ImportedBinding)
				if spec.ModuleExportName != nil {
					imported = spec.ModuleExportName.StringValue()
				}
				local := string(spec.ImportedBinding)
				specSpan, _ := c.info.spanOf(spec)
				if modExp == nil {
					env.defineValue(local, tsAny, true)
					continue
				}
				if vt, ok := modExp.Values[imported]; ok {
					env.defineValue(local, vt, true)
					if tt, hasT := modExp.Types[imported]; hasT {
						env.defineType(local, tt)
					}
				} else if _, hasTypeOnly := modExp.Types[imported]; hasTypeOnly {
					c.reportError(specSpan, fmt.Sprintf("%q is a type and must be imported using 'import type' or 'import { type %s }'", imported, imported))
					env.defineType(local, modExp.Types[imported])
				} else {
					c.reportError(specSpan, fmt.Sprintf("module %q has no exported member %q", specStr, imported))
					env.defineValue(local, tsAny, true)
				}
			}
		}
	}

	// Re-hoist function/class signatures now that imported types are in env so
	// function parameters/returns that reference imported types resolve accurately.
	c.rehoistFunctionsAndClasses(decls, stmts, env)
	c.publishHoistedModuleExports(decls, exportedNames, defaultExportName, env, exports)

	// Phase C: Check all module items in order and populate remaining exports.
	for _, item := range mod.ModuleItemList {
		switch mi := item.(type) {
		case *ModuleItemStatementListItem:
			c.checkStatementListItem(mi.StatementListItem, env)
		case *ModuleItemExportDeclaration:
			c.checkModuleExportDeclaration(mi, env, exports)
		}
	}

	c.validateScopeTypeDecls(decls, env)

	// Phase D: Publish exported types & type re-exports.
	if decls != nil {
		for _, alias := range decls.TypeAliases {
			if alias.Exported {
				if t, ok := env.lookupType(alias.Name); ok {
					exports.Types[alias.Name] = t
				}
			}
		}
		for _, iface := range decls.Interfaces {
			if iface.Exported {
				if t, ok := env.lookupType(iface.Name); ok {
					exports.Types[iface.Name] = t
				}
			}
		}
		for _, enumDecl := range decls.Enums {
			if enumDecl.Exported {
				if t, ok := env.lookupType(enumDecl.Name); ok {
					exports.Types[enumDecl.Name] = t
				}
				if b, ok := env.lookupValue(enumDecl.Name); ok {
					exports.Values[enumDecl.Name] = b.Type
				}
			}
		}
		for _, amb := range decls.AmbientValues {
			if amb.Exported {
				if b, ok := env.lookupValue(amb.Name); ok {
					exports.Values[amb.Name] = b.Type
				}
				if t, ok := env.lookupType(amb.Name); ok {
					exports.Types[amb.Name] = t
				}
			}
		}
		for _, te := range decls.TypeExports {
			if te.ModuleSpecifier != "" {
				modExp := c.resolveImportedModuleExports(te.ModuleSpecifier, te.Span, true)
				if modExp == nil {
					continue
				}
				if te.Star {
					if te.StarAs != "" {
						ns := newTSObject(te.StarAs)
						for k, v := range modExp.Types {
							ns.setProp(&tsProp{Name: k, Type: v, Readonly: true})
						}
						exports.Types[te.StarAs] = ns
					} else {
						for k, v := range modExp.Types {
							exports.Types[k] = v
						}
					}
					continue
				}
				for _, spec := range te.Specifiers {
					if t, ok := modExp.Types[spec.LocalName]; ok {
						exports.Types[spec.ExportName] = t
					} else if v, ok := modExp.Values[spec.LocalName]; ok {
						exports.Types[spec.ExportName] = v
					} else {
						c.reportError(spec.Span, fmt.Sprintf("module %q has no exported type %q", te.ModuleSpecifier, spec.LocalName))
					}
				}
				continue
			}
			for _, spec := range te.Specifiers {
				if t, ok := env.lookupType(spec.LocalName); ok {
					if spec.ExportName == "default" {
						exports.DefaultType = t
					} else {
						exports.Types[spec.ExportName] = t
					}
				} else if b, ok := env.lookupValue(spec.LocalName); ok {
					exports.Types[spec.ExportName] = b.Type
				} else {
					c.reportError(spec.Span, fmt.Sprintf("cannot export undeclared type %q", spec.LocalName))
				}
			}
		}
	}

	return exports
}

func (c *tsChecker) publishHoistedModuleExports(
	decls *tsScopeDecls,
	exportedNames map[string]bool,
	defaultExportName string,
	env *tsTypeEnv,
	exports *tsModuleExports,
) {
	if decls != nil {
		for _, alias := range decls.TypeAliases {
			if alias.Exported {
				if t, ok := env.lookupType(alias.Name); ok {
					exports.Types[alias.Name] = t
				}
			}
		}
		for _, iface := range decls.Interfaces {
			if iface.Exported {
				if t, ok := env.lookupType(iface.Name); ok {
					exports.Types[iface.Name] = t
				}
			}
		}
		for _, enumDecl := range decls.Enums {
			if enumDecl.Exported {
				if t, ok := env.lookupType(enumDecl.Name); ok {
					exports.Types[enumDecl.Name] = t
				}
				if b, ok := env.lookupValue(enumDecl.Name); ok {
					exports.Values[enumDecl.Name] = b.Type
				}
			}
		}
		for _, amb := range decls.AmbientValues {
			if amb.Exported {
				if b, ok := env.lookupValue(amb.Name); ok {
					exports.Values[amb.Name] = b.Type
				}
				if t, ok := env.lookupType(amb.Name); ok {
					exports.Types[amb.Name] = t
				}
			}
		}
	}
	for name := range exportedNames {
		if b, ok := env.lookupValue(name); ok {
			exports.Values[name] = b.Type
		}
		if t, ok := env.lookupType(name); ok {
			exports.Types[name] = t
		}
	}
	if defaultExportName != "" {
		if b, ok := env.lookupValue(defaultExportName); ok {
			exports.DefaultValue = b.Type
		}
		if t, ok := env.lookupType(defaultExportName); ok {
			exports.DefaultType = t
		}
	}
}

func (c *tsChecker) rehoistFunctionsAndClasses(decls *tsScopeDecls, list StatementList, env *tsTypeEnv) {
	if decls != nil && len(decls.TypeImports) > 0 {
		for _, amb := range decls.AmbientValues {
			c.registerAmbientValue(amb, env)
		}
	}
	for _, item := range list {
		declItem, ok := item.(*StatementListItemDeclaration)
		if !ok {
			continue
		}
		switch d := declItem.Declaration.(type) {
		case *ClassDeclaration:
			if d.IdentifierName != "" {
				c.preRegisterClass(d, env)
			}
		case *DeclarationHoistableFunction:
			c.hoistFunctionSignature(string(d.FunctionDeclaration.Identifier), d.FunctionDeclaration, d.FunctionDeclaration.FormalParameters, false, false, decls, env)
		case *DeclarationHoistableAsyncFunction:
			c.hoistFunctionSignature(string(d.AsyncFunctionDeclaration.Identifier), d.AsyncFunctionDeclaration, d.AsyncFunctionDeclaration.FormalParameters, true, false, decls, env)
		case *DeclarationHoistableGenerator:
			c.hoistFunctionSignature(string(d.GeneratorDeclaration.Identifier), d.GeneratorDeclaration, d.GeneratorDeclaration.FormalParameters, false, true, decls, env)
		case *DeclarationHoistableAsyncGenerator:
			c.hoistFunctionSignature(string(d.AsyncGeneratorDeclaration.Identifier), d.AsyncGeneratorDeclaration, d.AsyncGeneratorDeclaration.FormalParameters, true, true, decls, env)
		}
	}
}

func (c *tsChecker) checkModuleExportDeclaration(exp *ModuleItemExportDeclaration, env *tsTypeEnv, exports *tsModuleExports) {
	switch {
	case exp.Declaration != nil:
		c.checkDeclaration(exp.Declaration, env)
		for _, name := range moduleDeclarationBoundNames(exp.Declaration) {
			n := string(name)
			if b, ok := env.lookupValue(n); ok {
				exports.Values[n] = b.Type
			}
			if t, ok := env.lookupType(n); ok {
				exports.Types[n] = t
			}
		}
	case exp.DefaultHoistableDeclaration != nil:
		c.checkDeclaration(exp.DefaultHoistableDeclaration, env)
		names := moduleDeclarationBoundNames(exp.DefaultHoistableDeclaration)
		if len(names) > 0 {
			if b, ok := env.lookupValue(string(names[0])); ok {
				exports.DefaultValue = b.Type
			}
		}
	case exp.DefaultClassDeclaration != nil:
		c.checkClassDeclaration(exp.DefaultClassDeclaration, env)
		if exp.DefaultClassDeclaration.IdentifierName != "" {
			n := string(exp.DefaultClassDeclaration.IdentifierName)
			if b, ok := env.lookupValue(n); ok {
				exports.DefaultValue = b.Type
			}
			if t, ok := env.lookupType(n); ok {
				exports.DefaultType = t
			}
		} else {
			ctorT, instT := c.buildClassTypes(exp.DefaultClassDeclaration, exp.DefaultClassDeclaration.ClassTail, c.info.Classes[exp.DefaultClassDeclaration], env, "")
			exports.DefaultValue = ctorT
			exports.DefaultType = instT
		}
	case exp.DefaultExpression != nil:
		t := c.checkExpression(exp.DefaultExpression, env, nil)
		exports.DefaultValue = t
	case exp.NamedExports != nil && exp.NamedExports.ExportsList != nil:
		for _, spec := range exp.NamedExports.ExportsList.Items {
			local := spec.Name.StringValue()
			exported := local
			if spec.Alias != nil {
				exported = spec.Alias.StringValue()
			}
			if b, ok := env.lookupValue(local); ok {
				exports.Values[exported] = b.Type
			}
			if t, ok := env.lookupType(local); ok {
				exports.Types[exported] = t
			}
		}
	case exp.ExportFrom != nil:
		span, _ := c.info.spanOf(exp)
		specStr := exp.ExportFrom.ModuleSpecifier.Value
		modExp := c.resolveImportedModuleExports(specStr, span, false)
		if modExp == nil {
			return
		}
		clause := exp.ExportFrom.ExportFromClause
		switch {
		case clause.Star:
			for k, v := range modExp.Values {
				exports.Values[k] = v
			}
			for k, t := range modExp.Types {
				exports.Types[k] = t
			}
		case clause.StarAs != nil:
			nsName := clause.StarAs.StringValue()
			nsObj := newTSObject(nsName)
			for _, k := range sortedMapKeys(modExp.Values) {
				nsObj.setProp(&tsProp{Name: k, Type: modExp.Values[k], Readonly: true})
			}
			exports.Values[nsName] = nsObj
		case clause.NamedExports != nil && clause.NamedExports.ExportsList != nil:
			for _, spec := range clause.NamedExports.ExportsList.Items {
				srcName := spec.Name.StringValue()
				outName := srcName
				if spec.Alias != nil {
					outName = spec.Alias.StringValue()
				}
				if v, ok := modExp.Values[srcName]; ok {
					exports.Values[outName] = v
					if t, hasT := modExp.Types[srcName]; hasT {
						exports.Types[outName] = t
					}
				} else if _, hasTypeOnly := modExp.Types[srcName]; hasTypeOnly {
					specSpan, _ := c.info.spanOf(spec)
					c.reportError(specSpan, fmt.Sprintf("re-exporting type %q requires 'export type'", srcName))
				} else {
					specSpan, _ := c.info.spanOf(spec)
					c.reportError(specSpan, fmt.Sprintf("module %q has no exported member %q", specStr, srcName))
				}
			}
		}
	}
}

func (c *tsChecker) resolveImportedModuleExports(specifier string, span tsSpan, typeOnly bool) *tsModuleExports {
	if c.realm == nil || c.realm.Agent == nil || c.realm.Agent.HostHooks.HostLoadModule == nil {
		return nil
	}
	loader := c.realm.Agent.HostHooks.HostLoadModule
	referrer := ImportedModuleReferrer{Realm: c.realm}
	hostDef := HostDefined{
		FileName: c.source.Name,
		BaseDir:  c.source.BaseDir,
		Syntax:   c.source.Syntax,
	}
	resolution, err := loader.Resolve(referrer, specifier, hostDef)
	if err != nil {
		// For type-only imports, also try .d.ts sibling when .ts/.js failed.
		if typeOnly && strings.HasSuffix(specifier, ".js") {
			if alt, altErr := loader.Resolve(referrer, strings.TrimSuffix(specifier, ".js")+".d.ts", hostDef); altErr == nil {
				resolution, err = alt, nil
			}
		}
		if err != nil {
			c.reportError(span, fmt.Sprintf("cannot resolve module %q: %v", specifier, err))
			return nil
		}
	}
	if cached, ok := c.moduleCache[resolution.Identity]; ok {
		return cached
	}
	if c.checkingModules[resolution.Identity] {
		// Cyclic import: return empty placeholder so cycle terminates cleanly.
		return newTSModuleExports()
	}

	sourceText, err := loader.Load(resolution)
	if err != nil {
		if typeOnly && strings.HasSuffix(specifier, ".js") {
			if alt, altErr := loader.Resolve(referrer, strings.TrimSuffix(specifier, ".js")+".d.ts", hostDef); altErr == nil {
				if altText, loadErr := loader.Load(alt); loadErr == nil {
					resolution = alt
					sourceText = altText
					err = nil
				}
			}
		}
		if err != nil {
			c.reportError(span, fmt.Sprintf("cannot load module %q: %v", specifier, err))
			return nil
		}
	}

	depSyntax := resolution.HostDefined.Syntax
	if depSyntax == SyntaxJS && SyntaxModeForPath(resolution.Identity) == SyntaxTS {
		depSyntax = SyntaxTS
	}
	depHost := resolution.HostDefined
	depHost.Syntax = depSyntax
	depSource := Source{
		Text:    sourceText,
		Name:    depHost.FileName,
		BaseDir: depHost.BaseDir,
		Kind:    SourceModule,
		Syntax:  depSyntax,
	}

	var depMod *SourceTextModule
	var parseErr *Diagnostic
	func() {
		defer func() {
			if rec := recover(); rec != nil {
				if pf, ok := rec.(*parseFailure); ok {
					parseErr = syntaxDiagnostic(depSource, pf)
				} else {
					panic(rec)
				}
			}
		}()
		depMod = ParseModule(sourceText, c.realm, depHost)
	}()
	if parseErr != nil {
		c.diagnostics = append(c.diagnostics, parseErr)
		return nil
	}

	exports := newTSModuleExports()
	c.moduleCache[resolution.Identity] = exports
	c.checkingModules[resolution.Identity] = true
	defer delete(c.checkingModules, resolution.Identity)

	if depSyntax == SyntaxJS {
		// Interop with JS modules: export every declared name as `any` so mixed
		// JS+TS graphs type-check without false positives while catching typos.
		for _, entry := range depMod.Static.ExportEntries {
			if entry.ExportName == "default" {
				exports.DefaultValue = tsAny
			} else if entry.ExportName != "" {
				exports.Values[entry.ExportName] = tsAny
			}
		}
		return exports
	}

	subChecker := &tsChecker{
		source:           depSource,
		info:             depMod.TypeInfo,
		realm:            c.realm,
		nextID:           c.nextID + 1000,
		moduleCache:      c.moduleCache,
		checkingModules:  c.checkingModules,
		currentExportMap: exports,
	}
	depEnv := newTSTypeEnv(newTSBuiltinEnv())
	subChecker.checkModuleBody(depMod.ECMAScriptCode, depEnv)
	c.nextID = subChecker.nextID
	if len(subChecker.diagnostics) > 0 {
		c.diagnostics = append(c.diagnostics, subChecker.diagnostics...)
	}
	return exports
}

// MARK: - Scope Hoisting & Statement Checking

func (c *tsChecker) scopeDeclsOf(owner any) *tsScopeDecls {
	if c.info == nil || owner == nil {
		return nil
	}
	return c.info.ScopeDecls[owner]
}

func (c *tsChecker) checkScopeStatementList(owner any, list StatementList, env *tsTypeEnv) {
	decls := c.scopeDeclsOf(owner)
	c.hoistScopeDeclarations(decls, list, env)
	for _, item := range list {
		c.checkStatementListItem(item, env)
	}
	c.validateScopeTypeDecls(decls, env)
}

func (c *tsChecker) validateScopeTypeDecls(decls *tsScopeDecls, env *tsTypeEnv) {
	if decls == nil {
		return
	}
	for _, alias := range decls.TypeAliases {
		if len(alias.TypeParams) == 0 {
			if t, ok := env.lookupType(alias.Name); ok {
				_ = unwrapLazy(t)
			}
		}
	}
	for _, iface := range decls.Interfaces {
		if len(iface.TypeParams) == 0 {
			if t, ok := env.lookupType(iface.Name); ok {
				_ = unwrapLazy(t)
			}
		}
	}
}

func (c *tsChecker) hoistScopeDeclarations(decls *tsScopeDecls, list StatementList, env *tsTypeEnv) {
	if decls != nil {
		// 1. Pre-register lazy placeholders for all type aliases & interfaces so
		// mutually recursive types (including recursive generics!) resolve cleanly.
		for _, alias := range decls.TypeAliases {
			a := alias
			if len(a.TypeParams) > 0 {
				tps := c.makeTypeParams(a.TypeParams, env)
				cache := make(map[string]tsType)
				env.defineType(a.Name, &tsGenericType{
					Name:       a.Name,
					TypeParams: tps,
					Instantiate: func(args []tsType) tsType {
						key := genericCacheKey(args)
						if cached, ok := cache[key]; ok {
							return cached
						}
						lazy := &tsLazyType{Name: a.Name, resolving: true}
						cache[key] = lazy
						child := newTSTypeEnv(env)
						for i, tp := range tps {
							var arg tsType
							if i < len(args) {
								arg = args[i]
							} else if tp.Default != nil {
								arg = tp.Default
							} else {
								arg = tsAny
							}
							child.defineType(tp.Name, arg)
						}
						res := c.resolveTypeNode(a.Type, child)
						lazy.resolved = res
						lazy.resolving = false
						cache[key] = res
						return res
					},
				})
			} else {
				lazy := &tsLazyType{Name: a.Name}
				lazy.resolve = func() tsType {
					return c.resolveTypeNode(a.Type, env)
				}
				env.defineType(a.Name, lazy)
			}
		}

		for _, iface := range decls.Interfaces {
			ifDecl := iface
			if len(ifDecl.TypeParams) > 0 {
				tps := c.makeTypeParams(ifDecl.TypeParams, env)
				cache := make(map[string]*tsObject)
				env.defineType(ifDecl.Name, &tsGenericType{
					Name:       ifDecl.Name,
					TypeParams: tps,
					Instantiate: func(args []tsType) tsType {
						key := genericCacheKey(args)
						if cached, ok := cache[key]; ok {
							return cached
						}
						obj := newTSObject(ifDecl.Name)
						obj.TypeArgs = append([]tsType(nil), args...)
						cache[key] = obj
						child := newTSTypeEnv(env)
						for i, tp := range tps {
							var arg tsType
							if i < len(args) {
								arg = args[i]
							} else if tp.Default != nil {
								arg = tp.Default
							} else {
								arg = tsAny
							}
							child.defineType(tp.Name, arg)
						}
						c.populateInterfaceObject(obj, ifDecl, child)
						return obj
					},
				})
			} else {
				lazy := &tsLazyType{Name: ifDecl.Name}
				lazy.resolve = func() tsType {
					obj := newTSObject(ifDecl.Name)
					lazy.resolved = obj
					c.populateInterfaceObject(obj, ifDecl, env)
					return obj
				}
				env.defineType(ifDecl.Name, lazy)
			}
		}

		// 2. Register enums (both type union + runtime enum object).
		for _, enumDecl := range decls.Enums {
			c.registerEnumDeclaration(enumDecl, env)
		}

		// 3. Register ambient `declare` values.
		for _, amb := range decls.AmbientValues {
			c.registerAmbientValue(amb, env)
		}
	}

	// 4. Pre-register classes (so functions & other classes can reference class types).
	for _, item := range list {
		declItem, ok := item.(*StatementListItemDeclaration)
		if !ok {
			continue
		}
		if cls, ok := declItem.Declaration.(*ClassDeclaration); ok && cls.IdentifierName != "" {
			c.preRegisterClass(cls, env)
		}
	}

	// 5. Hoist function declarations & overload signatures.
	for _, item := range list {
		declItem, ok := item.(*StatementListItemDeclaration)
		if !ok {
			continue
		}
		switch d := declItem.Declaration.(type) {
		case *DeclarationHoistableFunction:
			c.hoistFunctionSignature(string(d.FunctionDeclaration.Identifier), d.FunctionDeclaration, d.FunctionDeclaration.FormalParameters, false, false, decls, env)
		case *DeclarationHoistableAsyncFunction:
			c.hoistFunctionSignature(string(d.AsyncFunctionDeclaration.Identifier), d.AsyncFunctionDeclaration, d.AsyncFunctionDeclaration.FormalParameters, true, false, decls, env)
		case *DeclarationHoistableGenerator:
			c.hoistFunctionSignature(string(d.GeneratorDeclaration.Identifier), d.GeneratorDeclaration, d.GeneratorDeclaration.FormalParameters, false, true, decls, env)
		case *DeclarationHoistableAsyncGenerator:
			c.hoistFunctionSignature(string(d.AsyncGeneratorDeclaration.Identifier), d.AsyncGeneratorDeclaration, d.AsyncGeneratorDeclaration.FormalParameters, true, true, decls, env)
		}
	}
}

func typeCacheKey(t tsType, depth int) string {
	if t == nil {
		return "<nil>"
	}
	if depth > 8 {
		return "<deep>"
	}
	switch v := t.(type) {
	case *tsTypeParam:
		return fmt.Sprintf("TP#%d:%s", v.ID, v.Name)
	case *tsArray:
		return fmt.Sprintf("[%s]%v", typeCacheKey(v.Element, depth+1), v.Readonly)
	case *tsTuple:
		parts := make([]string, len(v.Elements))
		for i, el := range v.Elements {
			parts[i] = fmt.Sprintf("%s:%v:%v", typeCacheKey(el.Type, depth+1), el.Optional, el.Rest)
		}
		return fmt.Sprintf("TUP(%s):%v", strings.Join(parts, ","), v.Readonly)
	case *tsUnion:
		parts := make([]string, len(v.Types))
		for i, sub := range v.Types {
			parts[i] = typeCacheKey(sub, depth+1)
		}
		return "U(" + strings.Join(parts, "|") + ")"
	case *tsIntersection:
		parts := make([]string, len(v.Types))
		for i, sub := range v.Types {
			parts[i] = typeCacheKey(sub, depth+1)
		}
		return "I(" + strings.Join(parts, "&") + ")"
	case *tsLazyType:
		if v.Name != "" {
			return fmt.Sprintf("L:%p:%s", v, v.Name)
		}
		return fmt.Sprintf("L:%p", v)
	case *tsObject:
		if v.Name != "" && len(v.TypeArgs) > 0 {
			argParts := make([]string, len(v.TypeArgs))
			for i, a := range v.TypeArgs {
				argParts[i] = typeCacheKey(a, depth+1)
			}
			return fmt.Sprintf("O:%s#%d<%s>", v.Name, v.ClassID, strings.Join(argParts, ","))
		}
		return v.String()
	default:
		return t.String()
	}
}

func genericCacheKey(args []tsType) string {
	parts := make([]string, len(args))
	for i, a := range args {
		parts[i] = typeCacheKey(a, 0)
	}
	return strings.Join(parts, ",")
}

func (c *tsChecker) populateInterfaceObject(obj *tsObject, iface *tsInterfaceDecl, env *tsTypeEnv) {
	for _, ext := range iface.Extends {
		extType := unwrapLazy(c.resolveTypeReference(ext, env))
		if extObj, ok := extType.(*tsObject); ok {
			for _, name := range extObj.PropOrder {
				cp := *extObj.Properties[name]
				obj.setProp(&cp)
			}
			obj.CallSigs = append(obj.CallSigs, extObj.CallSigs...)
			obj.ConstructSigs = append(obj.ConstructSigs, extObj.ConstructSigs...)
			if extObj.StringIndex != nil {
				obj.StringIndex = extObj.StringIndex
			}
			if extObj.NumberIndex != nil {
				obj.NumberIndex = extObj.NumberIndex
			}
		}
	}
	c.populateObjectTypeMembers(obj, iface.Members, env)
}

func (c *tsChecker) registerEnumDeclaration(decl *tsEnumDecl, env *tsTypeEnv) {
	enumID := c.allocID()
	enumObj := newTSObject("typeof " + decl.Name)
	enumObj.IsEnumObject = true
	enumObj.EnumID = enumID

	memberEnv := newTSTypeEnv(env)
	memberEnv.defineValue(decl.Name, enumObj, true)

	var nextNumeric float64
	hasNextNumeric := true
	hasAnyNumeric := false
	var memberUnionTypes []tsType
	constValues := make(map[string]float64)

	for _, member := range decl.Members {
		var valType tsType
		if member.Initializer == nil {
			if !hasNextNumeric {
				c.reportError(member.Span, fmt.Sprintf("enum member %q must have initializer", member.Name))
				valType = tsNumber
			} else {
				valType = tsNumberLit(nextNumeric)
				constValues[member.Name] = nextNumeric
				nextNumeric++
				hasAnyNumeric = true
			}
		} else {
			if num, ok := evalEnumConstantNumber(member.Initializer, constValues); ok {
				valType = tsNumberLit(num)
				constValues[member.Name] = num
				nextNumeric = num + 1
				hasNextNumeric = true
				hasAnyNumeric = true
			} else {
				initType := c.checkExpression(member.Initializer, memberEnv, nil)
				valType = initType
				if lit, ok := unwrapLazy(initType).(*tsLiteral); ok && lit.Kind == tsLitNumber {
					constValues[member.Name] = lit.NumberVal
					nextNumeric = lit.NumberVal + 1
					hasNextNumeric = true
					hasAnyNumeric = true
				} else if isAssignableTo(initType, tsNumber) {
					hasNextNumeric = false
					hasAnyNumeric = true
				} else if isAssignableTo(initType, tsString) {
					hasNextNumeric = false
				} else {
					c.reportError(member.Span, fmt.Sprintf("enum member initializer must be a number or string, got %q", initType.String()))
					hasNextNumeric = false
				}
			}
		}

		memberType := &tsEnumMemberType{
			EnumName:   decl.Name,
			EnumID:     enumID,
			MemberName: member.Name,
			ValueType:  valType,
		}
		memberUnionTypes = append(memberUnionTypes, memberType)
		enumObj.setProp(&tsProp{
			Name:     member.Name,
			Type:     memberType,
			Readonly: true,
		})
		if member.IsIdentifier {
			memberEnv.defineValue(member.Name, memberType, true)
		}
		// Qualified member type access (`Direction.Up`).
		env.defineType(decl.Name+"."+member.Name, memberType)
	}

	if hasAnyNumeric {
		enumObj.NumberIndex = &tsIndexSig{ValueType: tsString, Readonly: true}
	}

	enumType := makeUnion(memberUnionTypes...)
	env.defineType(decl.Name, enumType)
	env.defineValue(decl.Name, enumObj, true)
}

func evalEnumConstantNumber(expr Expression, prev map[string]float64) (float64, bool) {
	switch e := unwrapParens(expr).(type) {
	case *NumericLiteral:
		if e.Type == NumericTypeBigInt {
			return 0, false
		}
		v, err := strconv.ParseFloat(e.Value, 64)
		return v, err == nil
	case *IdentifierReference:
		v, ok := prev[string(e.Identifier)]
		return v, ok
	case *UnaryExpression:
		v, ok := evalEnumConstantNumber(e.Operand, prev)
		if !ok {
			return 0, false
		}
		switch e.Operator {
		case UnaryOperatorAddition:
			return v, true
		case UnaryOperatorSubtraction:
			return -v, true
		case UnaryOperatorBitwiseNot:
			return float64(^int32(v)), true
		}
	case *ExpressionBinaryExpression:
		l, lok := evalEnumConstantNumber(e.Left, prev)
		r, rok := evalEnumConstantNumber(e.Right, prev)
		if !lok || !rok {
			return 0, false
		}
		switch e.Operator {
		case BinaryOperatorAddition:
			return l + r, true
		case BinaryOperatorSubtraction:
			return l - r, true
		case BinaryOperatorMultiplication:
			return l * r, true
		case BinaryOperatorDivision:
			return l / r, true
		case BinaryOperatorRemainder:
			return math.Mod(l, r), true
		case BinaryOperatorExponentiation:
			return math.Pow(l, r), true
		case BinaryOperatorLeftShift:
			return float64(int32(l) << (uint32(r) & 0x1f)), true
		case BinaryOperatorRightShift:
			return float64(int32(l) >> (uint32(r) & 0x1f)), true
		case BinaryOperatorUnsignedRightShift:
			return float64(uint32(l) >> (uint32(r) & 0x1f)), true
		case BinaryOperatorBitwiseAnd:
			return float64(int32(l) & int32(r)), true
		case BinaryOperatorBitwiseOr:
			return float64(int32(l) | int32(r)), true
		case BinaryOperatorBitwiseXor:
			return float64(int32(l) ^ int32(r)), true
		}
	}
	return 0, false
}

func (c *tsChecker) registerAmbientValue(amb *tsAmbientValueDecl, env *tsTypeEnv) {
	switch amb.Kind {
	case tsAmbientConst, tsAmbientLet:
		t := tsType(tsAny)
		if amb.Type != nil {
			t = c.resolveTypeNode(amb.Type, env)
		}
		env.defineValue(amb.Name, t, amb.Kind == tsAmbientConst)
	case tsAmbientFunction:
		sig := c.buildSignatureFromParsed(amb.FunctionSig, env)
		// Support multiple ambient function overloads with the same name.
		if existing, ok := env.lookupValue(amb.Name); ok {
			if obj, ok := existing.Type.(*tsObject); ok && len(obj.CallSigs) > 0 {
				obj.CallSigs = append(obj.CallSigs, sig)
				return
			}
		}
		env.defineValue(amb.Name, newTSFunctionType(sig), false)
	case tsAmbientClass:
		ctorT, instT := c.buildAmbientClassTypes(amb, env)
		env.defineValue(amb.Name, ctorT, true)
		env.defineType(amb.Name, instT)
	}
}

func (c *tsChecker) buildAmbientClassTypes(amb *tsAmbientValueDecl, env *tsTypeEnv) (tsType, tsType) {
	classID := c.allocID()
	meta := amb.ClassMeta
	buildWith := func(classEnv *tsTypeEnv, typeArgs []tsType) (*tsObject, *tsObject) {
		inst := newTSObject(amb.Name)
		inst.ClassID = classID
		inst.IsAbstract = meta.IsAbstract
		inst.TypeArgs = typeArgs

		ctor := newTSObject("typeof " + amb.Name)
		ctor.IsAbstract = meta.IsAbstract
		var ctorSig *tsSignature

		for _, m := range meta.ErasedMembers {
			if m.Kind == tsMemberMethod && m.Name == "constructor" && !m.IsStatic {
				s := c.buildSignatureFromParsed(m.Signature, classEnv)
				s.ReturnType = inst
				s.IsAbstract = meta.IsAbstract
				ctorSig = s
				continue
			}
			target := inst
			if m.IsStatic {
				target = ctor
			}
			switch m.Kind {
			case tsMemberIndex:
				valT := tsType(tsAny)
				if m.FieldType != nil {
					valT = c.resolveTypeNode(m.FieldType, classEnv)
				}
				idxT := c.resolveTypeNode(m.IndexType, classEnv)
				if idxT == tsNumber {
					target.NumberIndex = &tsIndexSig{ValueType: valT, Readonly: m.IsReadonly}
				} else {
					target.StringIndex = &tsIndexSig{ValueType: valT, Readonly: m.IsReadonly}
				}
			case tsMemberProperty:
				ft := tsType(tsAny)
				if m.FieldType != nil {
					ft = c.resolveTypeNode(m.FieldType, classEnv)
				}
				target.setProp(&tsProp{
					Name:          m.Name,
					Type:          ft,
					Optional:      m.Optional,
					Readonly:      m.IsReadonly,
					Accessibility: m.Accessibility,
					IsAbstract:    m.IsAbstract,
					IsStatic:      m.IsStatic,
					OwnerClassID:  classID,
				})
			case tsMemberMethod, tsMemberGetter, tsMemberSetter:
				sig := c.buildSignatureFromParsed(m.Signature, classEnv)
				if m.Kind == tsMemberGetter {
					target.setProp(&tsProp{
						Name:          m.Name,
						Type:          sig.ReturnType,
						Readonly:      true,
						Accessibility: m.Accessibility,
						IsAbstract:    m.IsAbstract,
						IsStatic:      m.IsStatic,
						OwnerClassID:  classID,
					})
				} else if m.Kind == tsMemberSetter {
					paramT := tsType(tsAny)
					if len(sig.Params) > 0 {
						paramT = sig.Params[0].Type
					}
					if existing := target.Properties[m.Name]; existing != nil {
						existing.Readonly = false
					} else {
						target.setProp(&tsProp{
							Name:          m.Name,
							Type:          paramT,
							Accessibility: m.Accessibility,
							IsStatic:      m.IsStatic,
							OwnerClassID:  classID,
						})
					}
				} else {
					target.setProp(&tsProp{
						Name:          m.Name,
						Type:          newTSFunctionType(sig),
						Optional:      m.Optional,
						Accessibility: m.Accessibility,
						IsAbstract:    m.IsAbstract,
						IsStatic:      m.IsStatic,
						OwnerClassID:  classID,
					})
				}
			}
		}

		if ctorSig == nil {
			ctorSig = &tsSignature{ReturnType: inst, IsAbstract: meta.IsAbstract}
		}
		ctor.ConstructSigs = []*tsSignature{ctorSig}
		return ctor, inst
	}

	if len(meta.TypeParams) > 0 {
		tps := c.makeTypeParams(meta.TypeParams, env)
		tpEnv := newTSTypeEnv(env)
		tpArgs := make([]tsType, len(tps))
		for i, tp := range tps {
			tpEnv.defineType(tp.Name, tp)
			tpArgs[i] = tp
		}
		ctor, _ := buildWith(tpEnv, tpArgs)
		for _, sig := range ctor.ConstructSigs {
			sig.TypeParams = tps
		}
		cache := make(map[string]*tsObject)
		genInst := &tsGenericType{
			Name:       amb.Name,
			TypeParams: tps,
			Instantiate: func(args []tsType) tsType {
				key := genericCacheKey(args)
				if cached, ok := cache[key]; ok {
					return cached
				}
				placeholder := newTSObject(amb.Name)
				placeholder.ClassID = classID
				placeholder.IsAbstract = meta.IsAbstract
				placeholder.TypeArgs = append([]tsType(nil), args...)
				cache[key] = placeholder

				child := newTSTypeEnv(env)
				instArgs := make([]tsType, len(tps))
				for i, tp := range tps {
					var a tsType
					if i < len(args) {
						a = args[i]
					} else if tp.Default != nil {
						a = tp.Default
					} else {
						a = tsAny
					}
					child.defineType(tp.Name, a)
					instArgs[i] = a
				}
				_, built := buildWith(child, instArgs)
				*placeholder = *built
				return placeholder
			},
		}
		return ctor, genInst
	}

	return buildWith(env, nil)
}

func (c *tsChecker) hoistFunctionSignature(
	name string,
	node any,
	params *FormalParameters,
	isAsync bool,
	isGenerator bool,
	decls *tsScopeDecls,
	env *tsTypeEnv,
) {
	if name == "" {
		return
	}
	if decls != nil && len(decls.FunctionOverloads[name]) > 0 {
		fnObj := newTSObject("")
		for _, ov := range decls.FunctionOverloads[name] {
			fnObj.CallSigs = append(fnObj.CallSigs, c.buildSignatureFromParsed(ov, env))
		}
		env.defineValue(name, fnObj, false)
		return
	}
	meta := c.info.Functions[node]
	sig := c.buildFunctionSignature(meta, params, isAsync, isGenerator, env, nil, false)
	env.defineValue(name, newTSFunctionType(sig), false)
}

func (c *tsChecker) checkStatementListItem(item StatementListItem, env *tsTypeEnv) {
	if item == nil {
		return
	}
	switch it := item.(type) {
	case *StatementListItemDeclaration:
		c.checkDeclaration(it.Declaration, env)
	case *StatementListItemStatement:
		c.checkStatement(it.Statement, env)
	}
}

func (c *tsChecker) checkDeclaration(decl Declaration, env *tsTypeEnv) {
	if decl == nil {
		return
	}
	switch d := decl.(type) {
	case *LexicalDeclaration:
		c.checkLexicalDeclaration(d, env)
	case *DeclarationHoistableFunction:
		c.checkFunctionBodyWithMeta(d.FunctionDeclaration, d.FunctionDeclaration.FormalParameters, d.FunctionDeclaration.Body, false, false, env, nil)
	case *DeclarationHoistableAsyncFunction:
		c.checkFunctionBodyWithMeta(d.AsyncFunctionDeclaration, d.AsyncFunctionDeclaration.FormalParameters, d.AsyncFunctionDeclaration.Body, true, false, env, nil)
	case *DeclarationHoistableGenerator:
		c.checkFunctionBodyWithMeta(d.GeneratorDeclaration, d.GeneratorDeclaration.FormalParameters, d.GeneratorDeclaration.Body, false, true, env, nil)
	case *DeclarationHoistableAsyncGenerator:
		c.checkFunctionBodyWithMeta(d.AsyncGeneratorDeclaration, d.AsyncGeneratorDeclaration.FormalParameters, d.AsyncGeneratorDeclaration.Body, true, true, env, nil)
	case *ClassDeclaration:
		c.checkClassDeclaration(d, env)
	}
}

func (c *tsChecker) checkLexicalDeclaration(decl *LexicalDeclaration, env *tsTypeEnv) {
	isConst := decl.Type == LetOrConstConst
	for _, binding := range decl.BindingList.Items {
		// Skip already-registered runtime enum binding (`const E = <EnumExpression>`).
		if _, isEnum := binding.Initializer.(*EnumExpression); isEnum {
			continue
		}

		var annType tsType
		meta := c.info.Bindings[binding]
		if meta != nil && meta.Type != nil {
			annType = c.resolveTypeNode(meta.Type, env)
		}

		var initType tsType
		if binding.Initializer != nil {
			initType = c.checkExpression(binding.Initializer, env, annType)
		}

		if binding.Identifier != "" {
			name := string(binding.Identifier)
			if annType != nil {
				if initType != nil {
					c.checkAssignabilityWithExcess(binding.Initializer, initType, annType, binding)
				}
				env.defineValue(name, annType, isConst)
			} else if initType != nil {
				finalType := initType
				if !isConst {
					finalType = widenType(initType)
				}
				if finalType == tsNull || finalType == tsUndefined {
					if !isConst {
						finalType = tsAny
					}
				}
				env.defineValue(name, finalType, isConst)
			} else {
				// Unannotated `let x;` without initializer.
				env.defineValue(name, tsAny, isConst)
			}
			continue
		}

		if binding.BindingPattern != nil {
			sourceType := initType
			if annType != nil {
				if initType != nil {
					c.checkAssignabilityWithExcess(binding.Initializer, initType, annType, binding)
				}
				sourceType = annType
			}
			if sourceType == nil {
				sourceType = tsAny
			}
			c.bindPattern(binding.BindingPattern, sourceType, isConst, env)
		}
	}
}

func (c *tsChecker) bindPattern(pattern *BindingPattern, sourceType tsType, isConst bool, env *tsTypeEnv) {
	if pattern == nil {
		return
	}
	sourceType = unwrapLazy(sourceType)
	if pattern.ObjectBindingPattern != nil {
		for _, propGroup := range pattern.ObjectBindingPattern.Properties {
			usedKeys := make(map[string]bool)
			for _, bp := range propGroup.BindingPropertyList {
				if bp.SingleNameBinding != nil {
					name := string(bp.SingleNameBinding.BindingIdentifier)
					usedKeys[name] = true
					propT := c.lookupPropertyTypeForDestructure(sourceType, name, pattern)
					if bp.SingleNameBinding.Initializer != nil {
						initT := c.checkExpression(bp.SingleNameBinding.Initializer, env, stripNullish(propT))
						propT = makeUnion(stripNullish(propT), widenType(initT))
					}
					env.defineValue(name, propT, isConst)
				} else if bp.PropertyNameAndBindingElement != nil {
					key := propertyNameDisplay(bp.PropertyNameAndBindingElement.PropertyName)
					usedKeys[key] = true
					propT := c.lookupPropertyTypeForDestructure(sourceType, key, pattern)
					c.bindBindingElement(bp.PropertyNameAndBindingElement.BindingElement, propT, isConst, env)
				}
			}
			if propGroup.BindingRestProperty != nil {
				restName := string(propGroup.BindingRestProperty.BindingIdentifier)
				restObj := newTSObject("")
				if obj, ok := sourceType.(*tsObject); ok {
					for _, k := range obj.PropOrder {
						if usedKeys[k] {
							continue
						}
						cp := *obj.Properties[k]
						restObj.setProp(&cp)
					}
					restObj.StringIndex = obj.StringIndex
				}
				env.defineValue(restName, restObj, isConst)
			}
		}
	}
	if pattern.ArrayBindingPattern != nil {
		for idx, elem := range pattern.ArrayBindingPattern.Elements {
			if elem.Elision {
				continue
			}
			if elem.BindingRestElement != nil {
				restElemT := c.lookupIndexedElementType(sourceType, idx, true)
				switch r := elem.BindingRestElement.(type) {
				case *BindingRestElementIdentifier:
					env.defineValue(string(r.Identifier), &tsArray{Element: restElemT}, isConst)
				case *BindingRestElementPattern:
					c.bindPattern(r.Pattern, &tsArray{Element: restElemT}, isConst, env)
				}
				continue
			}
			if elem.BindingElement != nil {
				elT := c.lookupIndexedElementType(sourceType, idx, false)
				c.bindBindingElement(elem.BindingElement, elT, isConst, env)
			}
		}
	}
}

func (c *tsChecker) bindBindingElement(elem *BindingElement, sourceType tsType, isConst bool, env *tsTypeEnv) {
	if elem == nil {
		return
	}
	if elem.SingleNameBinding != nil {
		t := sourceType
		if elem.SingleNameBinding.Initializer != nil {
			initT := c.checkExpression(elem.SingleNameBinding.Initializer, env, stripNullish(t))
			t = makeUnion(stripNullish(t), widenType(initT))
		}
		env.defineValue(string(elem.SingleNameBinding.BindingIdentifier), t, isConst)
	} else if elem.BindingPattern != nil {
		t := sourceType
		if elem.Initializer != nil {
			initT := c.checkExpression(elem.Initializer, env, stripNullish(t))
			t = makeUnion(stripNullish(t), initT)
		}
		c.bindPattern(elem.BindingPattern, t, isConst, env)
	}
}

func (c *tsChecker) lookupPropertyTypeForDestructure(objType tsType, prop string, node any) tsType {
	objType = unwrapLazy(objType)
	if objType == tsAny {
		return tsAny
	}
	if obj, ok := objType.(*tsObject); ok {
		if p := obj.getProp(prop); p != nil {
			if p.Optional {
				return makeUnion(p.Type, tsUndefined)
			}
			return p.Type
		}
		if obj.StringIndex != nil {
			return obj.StringIndex.ValueType
		}
	}
	if bp := lookupBuiltinProperty(objType, prop); bp != nil {
		return bp.Type
	}
	c.reportNodeError(node, fmt.Sprintf("property %q does not exist on type %q", prop, objType.String()))
	return tsAny
}

func (c *tsChecker) lookupIndexedElementType(src tsType, index int, isRest bool) tsType {
	src = unwrapLazy(src)
	switch v := src.(type) {
	case *tsPrimitive:
		if v.Kind == tsPrimAny {
			return tsAny
		}
		if v.Kind == tsPrimString {
			return tsString
		}
	case *tsArray:
		return v.Element
	case *tsTuple:
		if isRest {
			var rest []tsType
			for i := index; i < len(v.Elements); i++ {
				if v.Elements[i].Rest {
					if arr, ok := unwrapLazy(v.Elements[i].Type).(*tsArray); ok {
						rest = append(rest, arr.Element)
					}
				} else {
					rest = append(rest, v.Elements[i].Type)
				}
			}
			if len(rest) == 0 {
				return tsNever
			}
			return makeUnion(rest...)
		}
		if index < len(v.Elements) {
			el := v.Elements[index]
			if el.Rest {
				if arr, ok := unwrapLazy(el.Type).(*tsArray); ok {
					return arr.Element
				}
				return tsAny
			}
			if el.Optional {
				return makeUnion(el.Type, tsUndefined)
			}
			return el.Type
		}
		if len(v.Elements) > 0 && v.Elements[len(v.Elements)-1].Rest {
			if arr, ok := unwrapLazy(v.Elements[len(v.Elements)-1].Type).(*tsArray); ok {
				return arr.Element
			}
		}
		return tsUndefined
	case *tsObject:
		if v.BuiltinKind == "Iterable" && len(v.TypeArgs) == 1 {
			return v.TypeArgs[0]
		}
		if v.NumberIndex != nil {
			return v.NumberIndex.ValueType
		}
	}
	return tsAny
}

func (c *tsChecker) checkStatement(stmt Statement, env *tsTypeEnv) {
	if stmt == nil {
		return
	}
	switch s := stmt.(type) {
	case *StatementEmpty:
		return
	case *BlockStatement:
		child := newTSTypeEnv(env)
		c.checkScopeStatementList(s.Block, s.Block.StatementList, child)
	case *StatementExpression:
		c.checkExpression(s.Expression, env, nil)
		if call, ok := unwrapParens(s.Expression).(*CallExpression); ok {
			c.applyAssertionCallNarrowing(call, env)
		}
	case *IfStatement:
		c.checkExpression(s.Condition, env, nil)
		thenEnv, elseEnv := c.narrowByCondition(s.Condition, env)
		c.checkStatement(s.Consequent, thenEnv)
		if s.Alternate != nil {
			c.checkStatement(s.Alternate, elseEnv)
		}
		// Propagate early-exit narrowing (e.g. `if (x === null) return;`).
		thenTerm := statementAlwaysTerminates(s.Consequent)
		elseTerm := s.Alternate != nil && statementAlwaysTerminates(s.Alternate)
		if thenTerm && !elseTerm {
			for k, v := range elseEnv.values {
				env.values[k] = v
			}
		} else if elseTerm && !thenTerm {
			for k, v := range thenEnv.values {
				env.values[k] = v
			}
		}
	case *BreakableStatement:
		if s.SwitchStatement != nil {
			c.checkSwitchStatement(s.SwitchStatement, env)
		} else if s.IterationStatement != nil {
			c.checkIterationStatement(s.IterationStatement, env)
		}
	case *ReturnStatement:
		c.checkReturnStatement(s, env)
	case *ThrowStatement:
		if s.Expression != nil {
			c.checkExpression(s.Expression, env, nil)
		}
	case *TryStatement:
		tryEnv := newTSTypeEnv(env)
		c.checkScopeStatementList(s.TryBlock, s.TryBlock.StatementList, tryEnv)
		if s.Catch != nil {
			catchEnv := newTSTypeEnv(env)
			if s.Catch.CatchParameter != nil {
				catchType := tsType(tsUnknown) // strict default: useUnknownInCatchVariables
				if annNode, ok := c.info.CatchTypes[s.Catch.CatchParameter]; ok && annNode != nil {
					resolved := c.resolveTypeNode(annNode, env)
					if resolved != tsAny && resolved != tsUnknown {
						c.reportError(annNode.tsTypeSpan(), "catch clause variable type annotation must be 'any' or 'unknown'")
					}
					catchType = resolved
				}
				if s.Catch.CatchParameter.Identifier != nil {
					catchEnv.defineValue(string(s.Catch.CatchParameter.Identifier.identifier), catchType, false)
				} else if s.Catch.CatchParameter.Pattern != nil {
					c.bindPattern(s.Catch.CatchParameter.Pattern, catchType, false, catchEnv)
				}
			}
			c.checkScopeStatementList(s.Catch.CatchBlock, s.Catch.CatchBlock.StatementList, catchEnv)
		}
		if s.FinallyBlock != nil {
			finEnv := newTSTypeEnv(env)
			c.checkScopeStatementList(s.FinallyBlock, s.FinallyBlock.StatementList, finEnv)
		}
	case *LabelledStatement:
		c.checkStatement(s.Item, env)
	case *BreakStatement, *StatementContinue:
		return
	}
}

func (c *tsChecker) checkSwitchStatement(sw *SwitchStatement, env *tsTypeEnv) {
	discType := c.checkExpression(sw.Expression, env, nil)
	if sw.CaseBlock == nil {
		return
	}

	// Track discriminant identifier or `obj.prop` for per-case & default narrowing.
	discIdentName := ""
	discObjName := ""
	discPropName := ""
	if id, ok := unwrapParens(sw.Expression).(*IdentifierReference); ok {
		discIdentName = string(id.Identifier)
	} else if o, p, ok := extractSimpleMember(sw.Expression); ok {
		discObjName = o
		discPropName = p
	}

	remainingIdentType := discType
	var remainingObjType tsType
	if discObjName != "" {
		if b, ok := env.lookupValue(discObjName); ok {
			remainingObjType = b.Type
		}
	}

	checkClauses := func(clauses []*CaseClause) {
		for _, cc := range clauses {
			caseValT := c.checkExpression(cc.Expression, env, nil)
			if !typesOverlap(discType, caseValT) {
				c.reportNodeError(cc.Expression, fmt.Sprintf("type %q is not comparable to type %q", caseValT.String(), discType.String()))
			}
			caseEnv := newTSTypeEnv(env)
			if discIdentName != "" {
				matched, excluded := narrowByValueMatch(remainingIdentType, caseValT)
				caseEnv.overrideValueType(discIdentName, matched)
				remainingIdentType = excluded
			} else if discObjName != "" && remainingObjType != nil {
				matched, excluded := narrowDiscriminatedUnion(remainingObjType, discPropName, caseValT)
				caseEnv.overrideValueType(discObjName, matched)
				remainingObjType = excluded
			}
			c.checkScopeStatementList(cc, cc.StatementList, caseEnv)
		}
	}

	checkClauses(sw.CaseBlock.CaseClauses)
	if sw.CaseBlock.DefaultClause != nil {
		defEnv := newTSTypeEnv(env)
		if discIdentName != "" {
			defEnv.overrideValueType(discIdentName, remainingIdentType)
		} else if discObjName != "" && remainingObjType != nil {
			defEnv.overrideValueType(discObjName, remainingObjType)
		}
		c.checkScopeStatementList(sw.CaseBlock.DefaultClause, sw.CaseBlock.DefaultClause.StatementList, defEnv)
	}
	checkClauses(sw.CaseBlock.CaseClausesAfterDefault)
}

func (c *tsChecker) checkIterationStatement(iter IterationStatement, env *tsTypeEnv) {
	switch it := iter.(type) {
	case *WhileStatement:
		c.checkExpression(it.Condition, env, nil)
		thenEnv, _ := c.narrowByCondition(it.Condition, env)
		c.checkStatement(it.Body, thenEnv)
	case *ForStatement:
		loopEnv := newTSTypeEnv(env)
		if it.Initializer != nil {
			switch init := it.Initializer.(type) {
			case *ForStatementInitializerLexicalDeclaration:
				c.checkLexicalDeclaration(init.LexicalDeclaration, loopEnv)
			case Expression:
				c.checkExpression(init, loopEnv, nil)
			}
		}
		bodyEnv := loopEnv
		if it.Condition != nil {
			c.checkExpression(it.Condition, loopEnv, nil)
			bodyEnv, _ = c.narrowByCondition(it.Condition, loopEnv)
		}
		if it.Increment != nil {
			c.checkExpression(it.Increment, loopEnv, nil)
		}
		c.checkStatement(it.Body, bodyEnv)
	case *ForOfStatement:
		iterType := c.checkExpression(it.Expression, env, nil)
		elemType := c.extractIterableElementType(iterType, it.IsAwait, it.Expression)
		loopEnv := newTSTypeEnv(env)
		if it.Initializer != nil && it.Initializer.ForDeclaration != nil {
			fd := it.Initializer.ForDeclaration
			isConst := fd.LetOrConst == LetOrConstConst
			if fd.ForBinding.BindingIdentifier != "" {
				loopEnv.defineValue(string(fd.ForBinding.BindingIdentifier), elemType, isConst)
			} else if fd.ForBinding.BindingPattern != nil {
				c.bindPattern(fd.ForBinding.BindingPattern, elemType, isConst, loopEnv)
			}
		} else if it.Initializer != nil && it.Initializer.LeftHandSideExpression != nil {
			lhsT := c.checkExpression(it.Initializer.LeftHandSideExpression, env, nil)
			if !isAssignableTo(elemType, lhsT) {
				c.reportNodeError(it.Initializer.LeftHandSideExpression, fmt.Sprintf("type %q is not assignable to type %q", elemType.String(), lhsT.String()))
			}
		}
		c.checkStatement(it.Body, loopEnv)
	}
}

func (c *tsChecker) extractIterableElementType(t tsType, isAwait bool, node any) tsType {
	t = unwrapLazy(t)
	switch v := t.(type) {
	case *tsPrimitive:
		if v.Kind == tsPrimAny {
			return tsAny
		}
		if v.Kind == tsPrimString {
			return tsString
		}
	case *tsLiteral:
		if v.Kind == tsLitString {
			return tsString
		}
	case *tsArray:
		if isAwait {
			return unwrapAwaitedType(v.Element, 0)
		}
		return v.Element
	case *tsTuple:
		var elems []tsType
		for _, el := range v.Elements {
			if el.Rest {
				if arr, ok := unwrapLazy(el.Type).(*tsArray); ok {
					elems = append(elems, arr.Element)
				}
			} else {
				elems = append(elems, el.Type)
			}
		}
		res := makeUnion(elems...)
		if isAwait {
			return unwrapAwaitedType(res, 0)
		}
		return res
	case *tsObject:
		switch v.BuiltinKind {
		case "Iterable", "Set":
			if len(v.TypeArgs) >= 1 {
				if isAwait {
					return unwrapAwaitedType(v.TypeArgs[0], 0)
				}
				return v.TypeArgs[0]
			}
		case "AsyncIterable":
			if len(v.TypeArgs) >= 1 {
				return v.TypeArgs[0]
			}
		case "Map":
			if len(v.TypeArgs) == 2 {
				return &tsTuple{Elements: []tsTupleElem{{Type: v.TypeArgs[0]}, {Type: v.TypeArgs[1]}}}
			}
		case "Generator", "AsyncGenerator", "Iterator":
			if len(v.TypeArgs) >= 1 {
				return v.TypeArgs[0]
			}
		}
		if elemT, ok := iterableElementFromSymbolIterator(v); ok {
			if isAwait {
				return unwrapAwaitedType(elemT, 0)
			}
			return elemT
		}
		if v.NumberIndex != nil {
			return v.NumberIndex.ValueType
		}
	}
	c.reportNodeError(node, fmt.Sprintf("type %q is not iterable", t.String()))
	return tsAny
}

func (c *tsChecker) checkReturnStatement(ret *ReturnStatement, env *tsTypeEnv) {
	if len(c.fnStack) == 0 {
		if ret.Expression != nil {
			c.checkExpression(ret.Expression, env, nil)
		}
		return
	}
	ctx := c.fnStack[len(c.fnStack)-1]
	expected := ctx.expectedReturn
	if ctx.isAsync && expected != nil {
		expected = unwrapAwaitedType(expected, 0)
	}
	if ctx.isConstructor {
		if ret.Expression != nil {
			c.checkExpression(ret.Expression, env, nil)
		}
		return
	}

	if ret.Expression == nil {
		if expected != nil && !isAssignableTo(tsUndefined, expected) && expected != tsVoid && !ctx.isGenerator {
			c.reportNodeError(ret, fmt.Sprintf("type 'undefined' is not assignable to return type %q", expected.String()))
		}
		ctx.inferredReturn = append(ctx.inferredReturn, tsVoid)
		return
	}

	valType := c.checkExpression(ret.Expression, env, expected)
	if ctx.isAsync {
		valType = unwrapAwaitedType(valType, 0)
	}
	if expected != nil && !ctx.isGenerator {
		if expected == tsVoid && valType != tsVoid && valType != tsUndefined && valType != tsAny && valType != tsNever {
			c.reportNodeError(ret.Expression, fmt.Sprintf("type %q is not assignable to return type 'void'", valType.String()))
		} else if expected != tsVoid {
			c.checkAssignabilityWithExcess(ret.Expression, valType, expected, ret.Expression)
		}
	}
	ctx.inferredReturn = append(ctx.inferredReturn, valType)
}

// MARK: - Functions & Arrows

func (c *tsChecker) buildSignatureFromParsed(sig *tsFunctionSignature, env *tsTypeEnv) *tsSignature {
	sigEnv := env
	var tps []*tsTypeParam
	if len(sig.TypeParams) > 0 {
		tps = c.makeTypeParams(sig.TypeParams, env)
		sigEnv = newTSTypeEnv(env)
		for _, tp := range tps {
			sigEnv.defineType(tp.Name, tp)
		}
	}
	var thisT tsType
	if sig.ThisType != nil {
		thisT = c.resolveTypeNode(sig.ThisType, sigEnv)
	}
	params := make([]*tsSigParam, len(sig.Params))
	for i, pm := range sig.Params {
		pt := tsType(tsAny)
		if pm.Type != nil {
			pt = c.resolveTypeNode(pm.Type, sigEnv)
		}
		params[i] = &tsSigParam{
			Name:     pm.Name,
			Type:     pt,
			Optional: pm.Optional,
			Rest:     pm.Rest,
		}
	}
	retT, pred := c.resolveReturnTypeNode(sig.ReturnType, params, sigEnv)
	if retT == nil {
		retT = tsVoid
	}
	return &tsSignature{
		TypeParams: tps,
		ThisType:   thisT,
		Params:     params,
		ReturnType: retT,
		Predicate:  pred,
	}
}

func (c *tsChecker) buildFunctionSignature(
	meta *tsFunctionMeta,
	formal *FormalParameters,
	isAsync bool,
	isGenerator bool,
	env *tsTypeEnv,
	contextualSig *tsSignature,
	reportImplicitAny bool,
) *tsSignature {
	sigEnv := env
	var tps []*tsTypeParam
	if meta != nil && len(meta.TypeParams) > 0 {
		tps = c.makeTypeParams(meta.TypeParams, env)
		sigEnv = newTSTypeEnv(env)
		for _, tp := range tps {
			sigEnv.defineType(tp.Name, tp)
		}
	}

	var thisT tsType
	if meta != nil && meta.ThisType != nil {
		thisT = c.resolveTypeNode(meta.ThisType, sigEnv)
	}

	var params []*tsSigParam
	if formal != nil {
		for i, item := range formal.Items {
			var pm *tsParamMeta
			if meta != nil && i < len(meta.Params) {
				pm = meta.Params[i]
			}
			var paramType tsType
			optional := false
			rest := false
			name := ""

			if pm != nil {
				name = pm.Name
				optional = pm.Optional
				rest = pm.Rest
				if pm.Type != nil {
					paramType = c.resolveTypeNode(pm.Type, sigEnv)
				}
			}

			switch it := item.(type) {
			case *FormalParameter:
				if it.BindingElement.SingleNameBinding != nil {
					if name == "" {
						name = string(it.BindingElement.SingleNameBinding.BindingIdentifier)
					}
					if it.BindingElement.SingleNameBinding.Initializer != nil {
						optional = true
						if paramType == nil {
							paramType = widenType(c.checkExpression(it.BindingElement.SingleNameBinding.Initializer, sigEnv, nil))
						}
					}
				} else if it.BindingElement.Initializer != nil {
					optional = true
					if paramType == nil {
						paramType = c.checkExpression(it.BindingElement.Initializer, sigEnv, nil)
					}
				}
			case *FormalParameterFunctionRestParameter:
				rest = true
				if id, ok := it.BindingRestElement.(*BindingRestElementIdentifier); ok && name == "" {
					name = string(id.Identifier)
				}
			}

			if paramType == nil && contextualSig != nil {
				if ctxP := paramTypeAt(contextualSig.Params, i); ctxP != nil {
					if rest {
						paramType = &tsArray{Element: ctxP}
					} else {
						paramType = ctxP
					}
				}
			}

			if paramType == nil {
				if reportImplicitAny {
					span := tsSpan{}
					if pm != nil {
						span = pm.Span
					}
					label := name
					if label == "" {
						label = fmt.Sprintf("param%d", i)
					}
					c.reportError(span, fmt.Sprintf("parameter %q implicitly has an 'any' type", label))
				}
				if rest {
					paramType = &tsArray{Element: tsAny}
				} else {
					paramType = tsAny
				}
			}

			params = append(params, &tsSigParam{
				Name:     name,
				Type:     paramType,
				Optional: optional,
				Rest:     rest,
			})
		}
	}

	var retT tsType
	var pred *tsPredicateInfo
	if meta != nil && meta.ReturnType != nil {
		retT, pred = c.resolveReturnTypeNode(meta.ReturnType, params, sigEnv)
	} else if contextualSig != nil && contextualSig.ReturnType != nil {
		retT = contextualSig.ReturnType
	} else if isGenerator {
		retT = makeGeneratorType(tsAny, tsAny, tsUnknown, isAsync)
	} else if isAsync {
		retT = makePromiseType(tsAny)
	} else {
		retT = tsAny
	}

	return &tsSignature{
		TypeParams: tps,
		ThisType:   thisT,
		Params:     params,
		ReturnType: retT,
		Predicate:  pred,
	}
}

func (c *tsChecker) checkFunctionBodyWithMeta(
	node any,
	formal *FormalParameters,
	body *FunctionBody,
	isAsync bool,
	isGenerator bool,
	env *tsTypeEnv,
	contextualSig *tsSignature,
) *tsSignature {
	meta := c.info.Functions[node]
	sig := c.buildFunctionSignature(meta, formal, isAsync, isGenerator, env, contextualSig, true)

	fnEnv := newTSTypeEnv(env)
	for _, tp := range sig.TypeParams {
		fnEnv.defineType(tp.Name, tp)
	}

	// Bind formal parameters into function body environment.
	if formal != nil {
		for i, item := range formal.Items {
			pType := sig.Params[i].Type
			if sig.Params[i].Optional && !sig.Params[i].Rest {
				hasDefault := false
				if fp, ok := item.(*FormalParameter); ok {
					hasDefault = (fp.BindingElement.SingleNameBinding != nil && fp.BindingElement.SingleNameBinding.Initializer != nil) ||
						fp.BindingElement.Initializer != nil
				}
				if !hasDefault {
					pType = makeUnion(pType, tsUndefined)
				}
			}
			switch it := item.(type) {
			case *FormalParameter:
				if it.BindingElement.SingleNameBinding != nil {
					if it.BindingElement.SingleNameBinding.Initializer != nil {
						initT := c.checkExpression(it.BindingElement.SingleNameBinding.Initializer, fnEnv, sig.Params[i].Type)
						if meta != nil && i < len(meta.Params) && meta.Params[i].Type != nil {
							c.checkAssignabilityWithExcess(it.BindingElement.SingleNameBinding.Initializer, initT, sig.Params[i].Type, it.BindingElement.SingleNameBinding.Initializer)
						}
					}
					fnEnv.defineValue(string(it.BindingElement.SingleNameBinding.BindingIdentifier), pType, false)
				} else if it.BindingElement.BindingPattern != nil {
					if it.BindingElement.Initializer != nil {
						c.checkExpression(it.BindingElement.Initializer, fnEnv, sig.Params[i].Type)
					}
					c.bindPattern(it.BindingElement.BindingPattern, pType, false, fnEnv)
				}
			case *FormalParameterFunctionRestParameter:
				switch r := it.BindingRestElement.(type) {
				case *BindingRestElementIdentifier:
					fnEnv.defineValue(string(r.Identifier), pType, false)
				case *BindingRestElementPattern:
					c.bindPattern(r.Pattern, pType, false, fnEnv)
				}
			}
		}
	}

	var expectedReturn tsType
	hasExplicitReturn := meta != nil && meta.ReturnType != nil
	if hasExplicitReturn {
		expectedReturn = sig.ReturnType
		if isAsync && !isGenerator {
			if obj, ok := unwrapLazy(expectedReturn).(*tsObject); !ok || obj.BuiltinKind != "Promise" {
				if expectedReturn != tsAny {
					c.reportError(meta.ReturnType.tsTypeSpan(), fmt.Sprintf("the return type of an async function must be 'Promise<T>', got %q", expectedReturn.String()))
				}
			}
		}
	} else if contextualSig != nil && contextualSig.ReturnType != nil && contextualSig.ReturnType != tsAny {
		// Only enforce contextual return type when it doesn't contain uninstantiated type params.
		if _, isTP := unwrapLazy(contextualSig.ReturnType).(*tsTypeParam); !isTP {
			expectedReturn = contextualSig.ReturnType
		}
	}

	var thisT tsType = sig.ThisType
	if thisT == nil && len(c.classStack) > 0 {
		thisT = c.classStack[len(c.classStack)-1]
	}

	ctx := &tsFunctionCheckContext{
		expectedReturn: expectedReturn,
		isAsync:        isAsync,
		isGenerator:    isGenerator,
		thisType:       thisT,
		predicate:      sig.Predicate,
	}
	c.fnStack = append(c.fnStack, ctx)
	if body != nil {
		c.checkScopeStatementList(body, body.StatementList, fnEnv)
	}
	c.fnStack = c.fnStack[:len(c.fnStack)-1]

	// Definite return check when an explicit non-void/undefined/any return type is declared.
	if hasExplicitReturn && !isGenerator && expectedReturn != nil {
		checkRet := expectedReturn
		if isAsync {
			checkRet = unwrapAwaitedType(checkRet, 0)
		}
		if checkRet != tsVoid && checkRet != tsAny && !isAssignableTo(tsUndefined, checkRet) &&
			(sig.Predicate == nil || !sig.Predicate.Asserts) {
			if body != nil && !statementListAlwaysTerminates(body.StatementList) {
				c.reportNodeError(node, fmt.Sprintf("a function whose declared type is neither 'undefined', 'void', nor 'any' must return a value (expected %q)", expectedReturn.String()))
			}
		}
	}

	if !hasExplicitReturn {
		inferred := tsType(tsVoid)
		if len(ctx.inferredReturn) > 0 {
			widened := make([]tsType, len(ctx.inferredReturn))
			for i, r := range ctx.inferredReturn {
				widened[i] = widenType(r)
			}
			inferred = makeUnion(widened...)
		}
		if isGenerator {
			sig.ReturnType = makeGeneratorType(tsAny, inferred, tsUnknown, isAsync)
		} else if isAsync {
			sig.ReturnType = makePromiseType(inferred)
		} else {
			sig.ReturnType = inferred
		}
	}

	// Update hoisted function value binding with inferred return type if applicable.
	if !hasExplicitReturn {
		switch fn := node.(type) {
		case *FunctionDeclaration:
			if b, ok := env.lookupValue(string(fn.Identifier)); ok {
				if obj, ok := b.Type.(*tsObject); ok && len(obj.CallSigs) == 1 {
					obj.CallSigs[0].ReturnType = sig.ReturnType
				}
			}
		case *AsyncFunctionDeclaration:
			if b, ok := env.lookupValue(string(fn.Identifier)); ok {
				if obj, ok := b.Type.(*tsObject); ok && len(obj.CallSigs) == 1 {
					obj.CallSigs[0].ReturnType = sig.ReturnType
				}
			}
		}
	}

	// Record static type hints for zero-warmup type-directed compilation.
	if c.info != nil && body != nil && !isAsync && !isGenerator {
		hints := &tsFuncTypeHints{
			ParamTypes: make([]IRType, len(sig.Params)),
			ReturnType: tsTypeToIRType(sig.ReturnType),
			LocalTypes: make(map[string]IRType, len(fnEnv.values)),
		}
		anyTyped := hints.ReturnType != IRTypeAny
		for i, p := range sig.Params {
			pt := tsTypeToIRType(p.Type)
			hints.ParamTypes[i] = pt
			if pt != IRTypeAny {
				anyTyped = true
			}
		}
		for name, b := range fnEnv.values {
			if lt := tsTypeToIRType(b.Type); lt != IRTypeAny {
				hints.LocalTypes[name] = lt
			}
		}
		hints.StaticTyped = anyTyped
		c.info.recordFuncHints(body, hints)
	}

	return sig
}

func tsTypeToIRType(t tsType) IRType {
	t = unwrapLazy(t)
	switch v := t.(type) {
	case *tsPrimitive:
		switch v.Kind {
		case tsPrimNumber:
			return IRTypeNumber
		case tsPrimBoolean:
			return IRTypeBool
		case tsPrimString:
			return IRTypeString
		}
	case *tsLiteral:
		switch v.Kind {
		case tsLitNumber:
			return IRTypeNumber
		case tsLitBoolean:
			return IRTypeBool
		case tsLitString:
			return IRTypeString
		}
	}
	return IRTypeAny
}

// MARK: - Class Checking

func (c *tsChecker) preRegisterClass(cls *ClassDeclaration, env *tsTypeEnv) {
	name := string(cls.IdentifierName)
	meta := c.info.Classes[cls]
	ctorT, instT := c.buildClassTypes(cls, cls.ClassTail, meta, env, name)
	env.defineValue(name, ctorT, true)
	env.defineType(name, instT)
}

func (c *tsChecker) buildClassTypes(node any, tail *ClassTail, meta *tsClassMeta, env *tsTypeEnv, registerName string) (tsType, tsType) {
	classID := c.allocID()
	name := registerName
	isAbstract := false
	if meta != nil {
		if name == "" {
			name = meta.Name
		}
		isAbstract = meta.IsAbstract
	}

	populate := func(inst *tsObject, ctor *tsObject, classEnv *tsTypeEnv) {
		var inheritedCtorSigs []*tsSignature

		// Resolve superclass if present.
		if tail != nil && tail.ClassHeritage != nil {
			superVal := unwrapLazy(c.checkExpression(tail.ClassHeritage, classEnv, nil))
			if superCtor, ok := superVal.(*tsObject); ok && len(superCtor.ConstructSigs) > 0 {
				sig := superCtor.ConstructSigs[0]
				superInst := sig.ReturnType
				var superSubst map[int]tsType
				if meta != nil && len(meta.SuperTypeArgs) > 0 && len(sig.TypeParams) > 0 {
					superSubst = make(map[int]tsType, len(sig.TypeParams))
					for i, tp := range sig.TypeParams {
						if i < len(meta.SuperTypeArgs) {
							superSubst[tp.ID] = c.resolveTypeNode(meta.SuperTypeArgs[i], classEnv)
						} else if tp.Default != nil {
							superSubst[tp.ID] = tp.Default
						} else {
							superSubst[tp.ID] = tsAny
						}
					}
					superInst = substituteType(superInst, superSubst)
				}
				if superObj, ok := unwrapLazy(superInst).(*tsObject); ok {
					inst.SuperClass = superObj
				}
				// Inherit superclass constructor signatures (for derived classes without explicit constructor).
				for _, scSig := range superCtor.ConstructSigs {
					derivedSig := scSig
					if len(superSubst) > 0 {
						derivedSig = instantiateSignature(scSig, superSubst)
					} else {
						cp := *scSig
						derivedSig = &cp
					}
					derivedSig.ReturnType = inst
					derivedSig.IsAbstract = isAbstract
					inheritedCtorSigs = append(inheritedCtorSigs, derivedSig)
				}
				// Copy static members from superclass constructor.
				for _, k := range superCtor.PropOrder {
					cp := *superCtor.Properties[k]
					ctor.setProp(&cp)
				}
			}
		}

		var ctorSigs []*tsSignature

		// Collect erased members (`declare`, `abstract`, index signatures, method overloads).
		if meta != nil {
			for _, m := range meta.ErasedMembers {
				if m.Kind == tsMemberMethod && m.Name == "constructor" && !m.IsStatic {
					s := c.buildSignatureFromParsed(m.Signature, classEnv)
					s.ReturnType = inst
					s.IsAbstract = isAbstract
					ctorSigs = append(ctorSigs, s)
					continue
				}
				target := inst
				if m.IsStatic {
					target = ctor
				}
				switch m.Kind {
				case tsMemberIndex:
					valT := tsType(tsAny)
					if m.FieldType != nil {
						valT = c.resolveTypeNode(m.FieldType, classEnv)
					}
					idxT := c.resolveTypeNode(m.IndexType, classEnv)
					if idxT == tsNumber {
						target.NumberIndex = &tsIndexSig{ValueType: valT, Readonly: m.IsReadonly}
					} else {
						target.StringIndex = &tsIndexSig{ValueType: valT, Readonly: m.IsReadonly}
					}
				case tsMemberProperty:
					ft := tsType(tsAny)
					if m.FieldType != nil {
						ft = c.resolveTypeNode(m.FieldType, classEnv)
					}
					target.setProp(&tsProp{
						Name:          m.Name,
						Type:          ft,
						Optional:      m.Optional,
						Readonly:      m.IsReadonly,
						Accessibility: m.Accessibility,
						IsAbstract:    m.IsAbstract,
						IsStatic:      m.IsStatic,
						OwnerClassID:  classID,
					})
				case tsMemberMethod, tsMemberGetter, tsMemberSetter:
					sig := c.buildSignatureFromParsed(m.Signature, classEnv)
					if m.Kind == tsMemberGetter {
						target.setProp(&tsProp{
							Name:          m.Name,
							Type:          sig.ReturnType,
							Readonly:      true,
							Accessibility: m.Accessibility,
							IsAbstract:    m.IsAbstract,
							IsStatic:      m.IsStatic,
							OwnerClassID:  classID,
						})
					} else if m.Kind == tsMemberSetter {
						paramT := tsType(tsAny)
						if len(sig.Params) > 0 {
							paramT = sig.Params[0].Type
						}
						if existing := target.Properties[m.Name]; existing != nil {
							existing.Readonly = false
						} else {
							target.setProp(&tsProp{
								Name:          m.Name,
								Type:          paramT,
								Accessibility: m.Accessibility,
								IsStatic:      m.IsStatic,
								OwnerClassID:  classID,
							})
						}
					} else {
						if existing := target.Properties[m.Name]; existing != nil {
							if fnObj, ok := existing.Type.(*tsObject); ok {
								fnObj.CallSigs = append(fnObj.CallSigs, sig)
								continue
							}
						}
						target.setProp(&tsProp{
							Name:          m.Name,
							Type:          newTSFunctionType(sig),
							Optional:      m.Optional,
							Accessibility: m.Accessibility,
							IsAbstract:    m.IsAbstract,
							IsStatic:      m.IsStatic,
							OwnerClassID:  classID,
						})
					}
				}
			}
		}

		// Collect runtime class fields & methods.
		if tail != nil && tail.ClassBody != nil && tail.ClassBody.ClassElementList != nil {
			for _, elem := range tail.ClassBody.ClassElementList.Items {
				var memberMeta *tsClassMemberMeta
				if meta != nil {
					memberMeta = meta.Members[elem]
				}
				switch e := elem.(type) {
				case *ClassElementFieldDefinition:
					fieldName := propertyNameDisplay(e.FieldDefinition.PropertyName)
					var ft tsType
					if memberMeta != nil && memberMeta.FieldType != nil {
						ft = c.resolveTypeNode(memberMeta.FieldType, classEnv)
					} else if e.FieldDefinition.Initializer != nil {
						ft = widenType(c.checkExpression(e.FieldDefinition.Initializer, classEnv, nil))
					} else {
						ft = tsAny
					}
					target := inst
					if e.IsStatic {
						target = ctor
					}
					acc := tsAccessPublic
					readonly := false
					optional := false
					if memberMeta != nil {
						acc = memberMeta.Accessibility
						readonly = memberMeta.IsReadonly
						optional = memberMeta.Optional
					}
					if strings.HasPrefix(fieldName, "#") {
						acc = tsAccessPrivate
					}
					target.setProp(&tsProp{
						Name:          fieldName,
						Type:          ft,
						Optional:      optional,
						Readonly:      readonly,
						Accessibility: acc,
						IsStatic:      e.IsStatic,
						OwnerClassID:  classID,
					})
				case *ClassElementMethodDefinition:
					def := e.MethodDefinition
					mName := propertyNameDisplay(def.PropertyName)
					fnMeta := c.info.Functions[def]
					formal, _, isAsync, isGen := extractMethodParts(def)
					sig := c.buildFunctionSignature(fnMeta, formal, isAsync, isGen, classEnv, nil, false)
					if mName == "constructor" && !e.IsStatic {
						sig.ReturnType = inst
						sig.IsAbstract = isAbstract
						if len(ctorSigs) == 0 {
							ctorSigs = []*tsSignature{sig}
						}
						continue
					}
					target := inst
					if e.IsStatic {
						target = ctor
					}
					acc := tsAccessPublic
					optional := false
					if memberMeta != nil {
						acc = memberMeta.Accessibility
						optional = memberMeta.Optional
					}
					if strings.HasPrefix(mName, "#") {
						acc = tsAccessPrivate
					}
					if def.Type == MethodDefinitionTypeGet {
						target.setProp(&tsProp{
							Name:          mName,
							Type:          sig.ReturnType,
							Readonly:      true,
							Accessibility: acc,
							IsStatic:      e.IsStatic,
							OwnerClassID:  classID,
						})
					} else if def.Type == MethodDefinitionTypeSet {
						paramT := tsType(tsAny)
						if len(sig.Params) > 0 {
							paramT = sig.Params[0].Type
						}
						if existing := target.Properties[mName]; existing != nil {
							existing.Readonly = false
						} else {
							target.setProp(&tsProp{
								Name:          mName,
								Type:          paramT,
								Accessibility: acc,
								IsStatic:      e.IsStatic,
								OwnerClassID:  classID,
							})
						}
					} else {
						// Preserve overload signatures if already declared for this method.
						if existing := target.Properties[mName]; existing == nil || existing.IsAbstract {
							target.setProp(&tsProp{
								Name:          mName,
								Type:          newTSFunctionType(sig),
								Optional:      optional,
								Accessibility: acc,
								IsStatic:      e.IsStatic,
								OwnerClassID:  classID,
							})
						}
					}
				}
			}
		}

		if len(ctorSigs) == 0 {
			if len(inheritedCtorSigs) > 0 {
				ctorSigs = inheritedCtorSigs
			} else {
				ctorSigs = []*tsSignature{{ReturnType: inst, IsAbstract: isAbstract}}
			}
		}
		ctor.ConstructSigs = ctorSigs
	}

	if meta != nil && len(meta.TypeParams) > 0 {
		tps := c.makeTypeParams(meta.TypeParams, env)
		cache := make(map[string]tsType)
		var genInst *tsGenericType
		genInst = &tsGenericType{
			Name:       name,
			TypeParams: tps,
			Instantiate: func(args []tsType) tsType {
				key := genericCacheKey(args)
				if cached, ok := cache[key]; ok {
					return cached
				}
				lazy := &tsLazyType{Name: name}
				cache[key] = lazy
				lazy.resolve = func() tsType {
					inst := newTSObject(name)
					inst.ClassID = classID
					inst.IsAbstract = isAbstract
					inst.TypeArgs = append([]tsType(nil), args...)
					lazy.resolved = inst

					child := newTSTypeEnv(env)
					if name != "" {
						child.defineType(name, genInst)
					}
					for i, tp := range tps {
						var a tsType
						if i < len(args) {
							a = args[i]
						} else if tp.Default != nil {
							a = tp.Default
						} else {
							a = tsAny
						}
						child.defineType(tp.Name, a)
					}
					tmpCtor := newTSObject("typeof " + name)
					tmpCtor.IsAbstract = isAbstract
					populate(inst, tmpCtor, child)
					return inst
				}
				return lazy
			},
		}

		if registerName != "" {
			env.defineType(registerName, genInst)
		}
		tpEnv := newTSTypeEnv(env)
		tpArgs := make([]tsType, len(tps))
		for i, tp := range tps {
			tpEnv.defineType(tp.Name, tp)
			tpArgs[i] = tp
		}
		if name != "" {
			tpEnv.defineType(name, genInst)
		}
		inst := newTSObject(name)
		inst.ClassID = classID
		inst.IsAbstract = isAbstract
		inst.TypeArgs = tpArgs
		cache[genericCacheKey(tpArgs)] = inst

		ctor := newTSObject("typeof " + name)
		ctor.IsAbstract = isAbstract
		populate(inst, ctor, tpEnv)
		for _, sig := range ctor.ConstructSigs {
			sig.TypeParams = tps
		}
		return ctor, genInst
	}

	inst := newTSObject(name)
	inst.ClassID = classID
	inst.IsAbstract = isAbstract
	ctor := newTSObject("typeof " + name)
	ctor.IsAbstract = isAbstract
	if registerName != "" {
		env.defineType(registerName, inst)
		env.defineValue(registerName, ctor, true)
	}
	populate(inst, ctor, env)
	return ctor, inst
}

func (c *tsChecker) checkClassDeclaration(cls *ClassDeclaration, env *tsTypeEnv) {
	meta := c.info.Classes[cls]
	c.checkClassBodyAndContracts(cls, cls.ClassTail, meta, env)
}

func (c *tsChecker) checkClassBodyAndContracts(node any, tail *ClassTail, meta *tsClassMeta, env *tsTypeEnv) {
	classEnv := newTSTypeEnv(env)
	var instObj *tsObject
	var ctorObj *tsObject

	if meta != nil && meta.Name != "" {
		if b, ok := env.lookupValue(meta.Name); ok {
			ctorObj, _ = unwrapLazy(b.Type).(*tsObject)
		}
		if t, ok := env.lookupType(meta.Name); ok {
			switch tv := unwrapLazy(t).(type) {
			case *tsObject:
				instObj = tv
			case *tsGenericType:
				tpArgs := make([]tsType, len(tv.TypeParams))
				for i, tp := range tv.TypeParams {
					classEnv.defineType(tp.Name, tp)
					tpArgs[i] = tp
				}
				instObj, _ = unwrapLazy(tv.Instantiate(tpArgs)).(*tsObject)
			}
		}
	}
	if instObj == nil {
		ctorT, instT := c.buildClassTypes(node, tail, meta, classEnv, "")
		ctorObj, _ = unwrapLazy(ctorT).(*tsObject)
		instObj, _ = unwrapLazy(instT).(*tsObject)
	}

	if instObj == nil {
		return
	}

	// 1. Validate `abstract` members only inside abstract classes & concrete classes implement all abstract base members.
	if meta != nil && !meta.IsAbstract {
		for _, m := range meta.ErasedMembers {
			if m.IsAbstract {
				c.reportError(m.Span, fmt.Sprintf("abstract member %q can only appear within an abstract class", m.Name))
			}
		}
		if instObj.SuperClass != nil {
			for _, name := range sortedPropNames(instObj.SuperClass.allProps()) {
				baseProp := instObj.SuperClass.getProp(name)
				if !baseProp.IsAbstract {
					continue
				}
				own := instObj.Properties[name]
				if own == nil || own.IsAbstract {
					c.reportNodeError(node, fmt.Sprintf("non-abstract class %q does not implement inherited abstract member %q", instObj.Name, name))
				}
			}
		}
	}

	// 2. Validate `implements` clauses.
	if meta != nil {
		for _, implNode := range meta.Implements {
			implT := unwrapLazy(c.resolveTypeNode(implNode, classEnv))
			if !isAssignableTo(instObj, implT) {
				c.reportError(implNode.tsTypeSpan(), fmt.Sprintf("class %q incorrectly implements interface %q", instObj.Name, implT.String()))
			}
		}
	}

	// 3. Check member initializers, `override` validity, and method bodies.
	c.classStack = append(c.classStack, instObj)
	defer func() {
		c.classStack = c.classStack[:len(c.classStack)-1]
	}()

	if tail == nil || tail.ClassBody == nil || tail.ClassBody.ClassElementList == nil {
		return
	}
	for _, elem := range tail.ClassBody.ClassElementList.Items {
		var memberMeta *tsClassMemberMeta
		if meta != nil {
			memberMeta = meta.Members[elem]
		}
		switch e := elem.(type) {
		case *ClassElementFieldDefinition:
			fieldName := propertyNameDisplay(e.FieldDefinition.PropertyName)
			if memberMeta != nil && memberMeta.IsOverride {
				if instObj.SuperClass == nil || instObj.SuperClass.getProp(fieldName) == nil {
					c.reportError(memberMeta.Span, fmt.Sprintf("member %q cannot have an 'override' modifier because it is not declared in the base class", fieldName))
				}
			}
			var fieldT tsType
			if memberMeta != nil && memberMeta.FieldType != nil {
				fieldT = c.resolveTypeNode(memberMeta.FieldType, classEnv)
			}
			if e.FieldDefinition.Initializer != nil {
				initT := c.checkExpression(e.FieldDefinition.Initializer, classEnv, fieldT)
				if fieldT != nil {
					c.checkAssignabilityWithExcess(e.FieldDefinition.Initializer, initT, fieldT, e.FieldDefinition.Initializer)
				}
			}
		case *ClassElementMethodDefinition:
			def := e.MethodDefinition
			mName := propertyNameDisplay(def.PropertyName)
			if memberMeta != nil && memberMeta.IsOverride {
				if instObj.SuperClass == nil || instObj.SuperClass.getProp(mName) == nil {
					c.reportError(memberMeta.Span, fmt.Sprintf("member %q cannot have an 'override' modifier because it is not declared in the base class", mName))
				}
			}
			formal, body, isAsync, isGen := extractMethodParts(def)
			isCtor := !e.IsStatic && mName == "constructor" && def.Type == MethodDefinitionTypeMethod
			if isCtor {
				c.checkConstructorBody(def, formal, body, instObj, classEnv)
			} else {
				thisType := tsType(instObj)
				if e.IsStatic && ctorObj != nil {
					thisType = ctorObj
				}
				c.checkMethodBody(def, formal, body, isAsync, isGen, thisType, classEnv)
			}
		case *ClassElementStaticBlock:
			blockEnv := newTSTypeEnv(classEnv)
			c.checkScopeStatementList(e, e.StatementList, blockEnv)
		}
	}
}

func (c *tsChecker) checkConstructorBody(def *MethodDefinition, formal *FormalParameters, body *FunctionBody, instObj *tsObject, env *tsTypeEnv) {
	meta := c.info.Functions[def]
	sig := c.buildFunctionSignature(meta, formal, false, false, env, nil, true)
	fnEnv := newTSTypeEnv(env)
	if formal != nil {
		for i, item := range formal.Items {
			pType := sig.Params[i].Type
			if sig.Params[i].Optional && !sig.Params[i].Rest {
				hasDefault := false
				if fp, ok := item.(*FormalParameter); ok {
					hasDefault = (fp.BindingElement.SingleNameBinding != nil && fp.BindingElement.SingleNameBinding.Initializer != nil) ||
						fp.BindingElement.Initializer != nil
				}
				if !hasDefault {
					pType = makeUnion(pType, tsUndefined)
				}
			}
			if fp, ok := item.(*FormalParameter); ok && fp.BindingElement.SingleNameBinding != nil {
				fnEnv.defineValue(string(fp.BindingElement.SingleNameBinding.BindingIdentifier), pType, false)
			} else if fp, ok := item.(*FormalParameter); ok && fp.BindingElement.BindingPattern != nil {
				c.bindPattern(fp.BindingElement.BindingPattern, pType, false, fnEnv)
			} else if rp, ok := item.(*FormalParameterFunctionRestParameter); ok {
				if id, ok := rp.BindingRestElement.(*BindingRestElementIdentifier); ok {
					fnEnv.defineValue(string(id.Identifier), pType, false)
				}
			}
		}
	}
	ctx := &tsFunctionCheckContext{
		isConstructor: true,
		thisType:      instObj,
	}
	c.fnStack = append(c.fnStack, ctx)
	if body != nil {
		c.checkScopeStatementList(body, body.StatementList, fnEnv)
	}
	c.fnStack = c.fnStack[:len(c.fnStack)-1]
}

func (c *tsChecker) checkMethodBody(def *MethodDefinition, formal *FormalParameters, body *FunctionBody, isAsync, isGen bool, thisType tsType, env *tsTypeEnv) {
	meta := c.info.Functions[def]
	if meta != nil && meta.ThisType == nil {
		// Propagate class instance/static `this` into method checking.
		saved := c.classStack
		if obj, ok := thisType.(*tsObject); ok {
			c.classStack = append(c.classStack, obj)
			defer func() { c.classStack = saved }()
		}
	}
	c.checkFunctionBodyWithMeta(def, formal, body, isAsync, isGen, env, nil)
}

func extractMethodParts(def *MethodDefinition) (*FormalParameters, *FunctionBody, bool, bool) {
	switch {
	case def.FunctionExpression != nil:
		return def.FunctionExpression.FormalParameters, def.FunctionExpression.Body, false, false
	case def.AsyncFunctionExpression != nil:
		return def.AsyncFunctionExpression.FormalParameters, def.AsyncFunctionExpression.Body, true, false
	case def.GeneratorExpression != nil:
		return def.GeneratorExpression.FormalParameters, def.GeneratorExpression.Body, false, true
	case def.AsyncGeneratorExpression != nil:
		return def.AsyncGeneratorExpression.FormalParameters, def.AsyncGeneratorExpression.Body, true, true
	default:
		return nil, nil, false, false
	}
}

// MARK: - Expression Checking

func (c *tsChecker) checkExpression(expr Expression, env *tsTypeEnv, expected tsType) tsType {
	if expr == nil {
		return tsUndefined
	}

	// Check if outermost wrapper is `as const` to activate deep readonly literal mode.
	var wrappers []tsExprWrapper
	if c.info != nil {
		wrappers = c.info.TypeWrappers[expr]
	}
	prevConstCtx := c.activeConstContext
	if len(wrappers) > 0 && wrappers[0].Kind == tsWrapAsConst {
		c.activeConstContext = true
	}

	// Do not pass outer expected type into expression if an `as` wrapper overrides it.
	innerExpected := expected
	if len(wrappers) > 0 && (wrappers[0].Kind == tsWrapAs || wrappers[0].Kind == tsWrapAsConst) {
		innerExpected = nil
	} else if len(wrappers) > 0 && wrappers[0].Kind == tsWrapSatisfies {
		innerExpected = c.resolveTypeNode(wrappers[0].Type, env)
	}

	baseType := c.checkExpressionBase(expr, env, innerExpected)
	c.activeConstContext = prevConstCtx

	// Apply TypeScript expression wrappers in inner-to-outer order (`!`, `as`, `as const`, `satisfies`, `<T>`).
	curType := baseType
	for _, w := range wrappers {
		switch w.Kind {
		case tsWrapNonNull:
			curType = stripNullish(curType)
		case tsWrapAsConst:
			curType = makeDeepReadonly(curType)
		case tsWrapAs:
			target := c.resolveTypeNode(w.Type, env)
			if !typesOverlap(curType, target) {
				c.reportError(w.Span, fmt.Sprintf("conversion of type %q to type %q may be a mistake because neither type sufficiently overlaps with the other; convert to 'unknown' first", curType.String(), target.String()))
			}
			curType = target
		case tsWrapSatisfies:
			target := c.resolveTypeNode(w.Type, env)
			c.checkAssignabilityWithExcess(expr, curType, target, expr)
			// `satisfies` validates compatibility while preserving the narrower inferred type!
		case tsWrapInstantiation:
			curType = c.applyInstantiationTypeArgs(curType, w.TypeArgs, w.Span, env)
		}
	}
	return curType
}

func makeDeepReadonly(t tsType) tsType {
	t = unwrapLazy(t)
	switch v := t.(type) {
	case *tsArray:
		return &tsArray{Element: makeDeepReadonly(v.Element), Readonly: true}
	case *tsTuple:
		elems := make([]tsTupleElem, len(v.Elements))
		for i, el := range v.Elements {
			elems[i] = tsTupleElem{Label: el.Label, Type: makeDeepReadonly(el.Type), Optional: el.Optional, Rest: el.Rest}
		}
		return &tsTuple{Elements: elems, Readonly: true}
	case *tsObject:
		if v.IsFreshLiteral {
			res := newTSObject(v.Name)
			for _, name := range v.PropOrder {
				p := v.Properties[name]
				res.setProp(&tsProp{
					Name:     p.Name,
					Type:     makeDeepReadonly(p.Type),
					Optional: p.Optional,
					Readonly: true,
				})
			}
			return res
		}
	}
	return t
}

func (c *tsChecker) applyInstantiationTypeArgs(calleeT tsType, argNodes []tsTypeNode, span tsSpan, env *tsTypeEnv) tsType {
	obj, ok := unwrapLazy(calleeT).(*tsObject)
	if !ok || (len(obj.CallSigs) == 0 && len(obj.ConstructSigs) == 0) {
		c.reportError(span, fmt.Sprintf("type %q is not generic", calleeT.String()))
		return calleeT
	}
	resolvedArgs := make([]tsType, len(argNodes))
	for i, n := range argNodes {
		resolvedArgs[i] = c.resolveTypeNode(n, env)
	}
	instObj := newTSObject(obj.Name)
	for _, sig := range obj.CallSigs {
		if len(sig.TypeParams) > 0 {
			subst := c.bindExplicitTypeArgs(sig.TypeParams, resolvedArgs, span)
			instSig := instantiateSignature(sig, subst)
			instObj.CallSigs = append(instObj.CallSigs, instSig)
		}
	}
	for _, sig := range obj.ConstructSigs {
		if len(sig.TypeParams) > 0 {
			subst := c.bindExplicitTypeArgs(sig.TypeParams, resolvedArgs, span)
			instSig := instantiateSignature(sig, subst)
			instObj.ConstructSigs = append(instObj.ConstructSigs, instSig)
		}
	}
	if len(instObj.CallSigs) == 0 && len(instObj.ConstructSigs) == 0 {
		return calleeT
	}
	return instObj
}

func (c *tsChecker) checkExpressionBase(expr Expression, env *tsTypeEnv, expected tsType) tsType {
	switch e := expr.(type) {
	case *ExpressionPrimary:
		return c.checkExpression(e.PrimaryExpression, env, expected)
	case *ParenthesizedExpression:
		return c.checkExpression(e.Expression, env, expected)
	case *LiteralNull:
		return tsNull
	case *LiteralBoolean:
		return tsBoolLit(e.Bool)
	case *NumericLiteral:
		if e.Type == NumericTypeBigInt {
			return tsBigIntLit(e.Value)
		}
		v, err := strconv.ParseFloat(e.Value, 64)
		if err != nil {
			return tsNumber
		}
		return tsNumberLit(v)
	case *StringLiteral:
		return tsStringLit(e.Value)
	case *PrimaryExpressionRegularExpressionLiteral:
		return makeRegExpType()
	case *TemplateLiteral:
		if e.TemplateHead == nil && len(e.Spans) == 1 && e.Spans[0].Expression == nil {
			if cooked, ok := e.Spans[0].TV(); ok {
				return tsStringLit(string(cooked))
			}
			return tsString
		}
		for _, span := range e.Spans {
			if span.Expression != nil {
				c.checkExpression(span.Expression, env, nil)
			}
		}
		return tsString
	case *PrimaryExpressionThis:
		if len(c.fnStack) > 0 && c.fnStack[len(c.fnStack)-1].thisType != nil {
			return c.fnStack[len(c.fnStack)-1].thisType
		}
		if len(c.classStack) > 0 {
			return c.classStack[len(c.classStack)-1]
		}
		return tsUndefined
	case *IdentifierReference:
		name := string(e.Identifier)
		if b, ok := env.lookupValue(name); ok {
			return b.Type
		}
		if !c.suppressUnresolved {
			c.reportNodeError(e, fmt.Sprintf("cannot find name %q", name))
		}
		return tsAny
	case *ArrayLiteral:
		return c.checkArrayLiteral(e, env, expected)
	case *PrimaryExpressionObjectLiteral:
		return c.checkObjectLiteral(e, env, expected)
	case *ArrowFunction:
		var ctxSig *tsSignature
		if expected != nil {
			if obj, ok := unwrapLazy(expected).(*tsObject); ok && len(obj.CallSigs) > 0 {
				ctxSig = obj.CallSigs[0]
			}
		}
		sig := c.checkFunctionBodyWithMeta(e, e.FormalParameters, e.Body, false, false, env, ctxSig)
		return newTSFunctionType(sig)
	case *AsyncArrowFunction:
		var ctxSig *tsSignature
		if expected != nil {
			if obj, ok := unwrapLazy(expected).(*tsObject); ok && len(obj.CallSigs) > 0 {
				ctxSig = obj.CallSigs[0]
			}
		}
		sig := c.checkFunctionBodyWithMeta(e, e.FormalParameters, e.Body, true, false, env, ctxSig)
		return newTSFunctionType(sig)
	case *FunctionExpression:
		var ctxSig *tsSignature
		if expected != nil {
			if obj, ok := unwrapLazy(expected).(*tsObject); ok && len(obj.CallSigs) > 0 {
				ctxSig = obj.CallSigs[0]
			}
		}
		fnEnv := env
		if e.Identifier != "" {
			fnEnv = newTSTypeEnv(env)
			meta := c.info.Functions[e]
			preSig := c.buildFunctionSignature(meta, e.FormalParameters, false, false, env, ctxSig, false)
			fnEnv.defineValue(string(e.Identifier), newTSFunctionType(preSig), true)
		}
		sig := c.checkFunctionBodyWithMeta(e, e.FormalParameters, e.Body, false, false, fnEnv, ctxSig)
		return newTSFunctionType(sig)
	case *AsyncFunctionExpression:
		var ctxSig *tsSignature
		if expected != nil {
			if obj, ok := unwrapLazy(expected).(*tsObject); ok && len(obj.CallSigs) > 0 {
				ctxSig = obj.CallSigs[0]
			}
		}
		sig := c.checkFunctionBodyWithMeta(e, e.FormalParameters, e.Body, true, false, env, ctxSig)
		return newTSFunctionType(sig)
	case *GeneratorExpression:
		sig := c.checkFunctionBodyWithMeta(e, e.FormalParameters, e.Body, false, true, env, nil)
		return newTSFunctionType(sig)
	case *PrimaryExpressionAsyncGeneratorExpression:
		sig := c.checkFunctionBodyWithMeta(e, e.FormalParameters, e.Body, true, true, env, nil)
		return newTSFunctionType(sig)
	case *ClassExpression:
		meta := c.info.Classes[e]
		ctorT, instT := c.buildClassTypes(e, e.ClassTail, meta, env, string(e.IdentifierName))
		clsEnv := env
		if e.IdentifierName != "" {
			clsEnv = newTSTypeEnv(env)
			clsEnv.defineValue(string(e.IdentifierName), ctorT, true)
			clsEnv.defineType(string(e.IdentifierName), instT)
		}
		c.checkClassBodyAndContracts(e, e.ClassTail, meta, clsEnv)
		return ctorT
	case *MemberExpression:
		return c.checkMemberExpression(e, env)
	case *OptionalExpression:
		return c.checkOptionalExpression(e, env)
	case *CallExpression:
		return c.checkCallExpression(e, env)
	case *NewExpression:
		return c.checkNewExpression(e, env)
	case *UnaryExpression:
		return c.checkUnaryExpression(e, env)
	case *UpdateExpression:
		opT := c.checkExpression(e.Operand, env, nil)
		c.checkMutationAllowed(e.Operand, env)
		if !isAssignableTo(opT, tsNumber) && !isAssignableTo(opT, tsBigInt) {
			c.reportNodeError(e.Operand, fmt.Sprintf("an arithmetic operand must be of type 'number' or 'bigint', got %q", opT.String()))
		}
		return widenType(opT)
	case *ExpressionBinaryExpression:
		return c.checkBinaryExpression(e, env)
	case *EqualityExpression:
		l := c.checkExpression(e.Left, env, nil)
		r := c.checkExpression(e.Right, env, nil)
		if !typesOverlap(l, r) {
			c.reportNodeError(e, fmt.Sprintf("this comparison appears to be unintentional because types %q and %q have no overlap", l.String(), r.String()))
		}
		return tsBoolean
	case *RelationalExpression:
		l := c.checkExpression(e.Left, env, nil)
		r := c.checkExpression(e.Right, env, nil)
		if e.Operator == RelationalOperatorInstanceof {
			return tsBoolean
		}
		if !isComparableOperand(l) || !isComparableOperand(r) || (!typesOverlap(widenType(l), widenType(r)) && l != tsAny && r != tsAny) {
			c.reportNodeError(e, fmt.Sprintf("operator cannot be applied to types %q and %q", l.String(), r.String()))
		}
		return tsBoolean
	case *ExpressionLogicalExpression:
		return c.checkLogicalExpression(e, env, expected)
	case *ConditionalExpression:
		c.checkExpression(e.Test, env, nil)
		thenEnv, elseEnv := c.narrowByCondition(e.Test, env)
		conT := c.checkExpression(e.Consequent, thenEnv, expected)
		altT := c.checkExpression(e.Alternate, elseEnv, expected)
		return makeUnion(conT, altT)
	case *AssignmentExpression:
		return c.checkAssignmentExpression(e, env)
	case *ExpressionSequenceExpression:
		var last tsType = tsUndefined
		for i, sub := range e.Expressions {
			var subExp tsType
			if i == len(e.Expressions)-1 {
				subExp = expected
			}
			last = c.checkExpression(sub, env, subExp)
		}
		return last
	case *AwaitExpression:
		inner := c.checkExpression(e.Expression, env, nil)
		return unwrapAwaitedType(inner, 0)
	case *YieldExpression:
		if e.AssignmentExpression != nil {
			c.checkExpression(e.AssignmentExpression, env, nil)
		}
		return tsAny
	case *SuperCall:
		for _, arg := range e.Arguments {
			if sp, ok := arg.(*ArgumentSpreadElement); ok {
				c.checkExpression(sp.Spread, env, nil)
			} else {
				c.checkExpression(arg, env, nil)
			}
		}
		if len(c.classStack) > 0 {
			return c.classStack[len(c.classStack)-1]
		}
		return tsAny
	case *SuperPropertyIdentifier:
		if len(c.classStack) > 0 && c.classStack[len(c.classStack)-1].SuperClass != nil {
			if p := c.classStack[len(c.classStack)-1].SuperClass.getProp(string(e.IdentifierName)); p != nil {
				return p.Type
			}
		}
		return tsAny
	case *SuperPropertyExpression:
		c.checkExpression(e.Expression, env, nil)
		return tsAny
	case *ExpressionImportCall:
		c.checkExpression(e.Expression, env, nil)
		if lit, ok := e.Expression.(*StringLiteral); ok && c.realm != nil && c.realm.Agent != nil && c.realm.Agent.HostHooks.HostLoadModule != nil {
			savedDiags := len(c.diagnostics)
			modExp := c.resolveImportedModuleExports(lit.Value, tsSpan{}, false)
			if len(c.diagnostics) > savedDiags {
				c.diagnostics = c.diagnostics[:savedDiags]
			}
			if modExp != nil {
				nsObj := newTSObject(lit.Value)
				for _, k := range sortedMapKeys(modExp.Values) {
					nsObj.setProp(&tsProp{Name: k, Type: modExp.Values[k], Readonly: true})
				}
				if modExp.DefaultValue != nil {
					nsObj.setProp(&tsProp{Name: "default", Type: modExp.DefaultValue, Readonly: true})
				}
				return makePromiseType(nsObj)
			}
		}
		return makePromiseType(tsAny)
	case *MetaPropertyNewTarget:
		return tsAny
	case *MetaPropertyImportMeta:
		meta := newTSObject("ImportMeta")
		meta.setProp(&tsProp{Name: "url", Type: tsString, Readonly: true})
		return meta
	case *EnumExpression:
		return tsObjectT
	default:
		return tsAny
	}
}

func isComparableOperand(t tsType) bool {
	t = unwrapLazy(t)
	if t == tsAny {
		return true
	}
	if u, ok := t.(*tsUnion); ok {
		for _, sub := range u.Types {
			if !isComparableOperand(sub) {
				return false
			}
		}
		return true
	}
	return isAssignableTo(t, tsNumber) || isAssignableTo(t, tsString) || isAssignableTo(t, tsBigInt)
}

func (c *tsChecker) checkArrayLiteral(arr *ArrayLiteral, env *tsTypeEnv, expected tsType) tsType {
	if c.activeConstContext {
		var elems []tsTupleElem
		for _, item := range arr.ElementList {
			switch it := item.(type) {
			case *ArrayElementExpression:
				elems = append(elems, tsTupleElem{Type: c.checkExpression(it.Expression, env, nil)})
			case *ArrayElementSpread:
				spT := unwrapLazy(c.checkExpression(it.Spread, env, nil))
				if tup, ok := spT.(*tsTuple); ok {
					elems = append(elems, tup.Elements...)
				} else if a, ok := spT.(*tsArray); ok {
					elems = append(elems, tsTupleElem{Type: a, Rest: true})
				} else {
					elems = append(elems, tsTupleElem{Type: &tsArray{Element: tsAny}, Rest: true})
				}
			case *ArrayElementElision:
				elems = append(elems, tsTupleElem{Type: tsUndefined})
			}
		}
		return &tsTuple{Elements: elems, Readonly: true}
	}

	// If contextually typed as a tuple, infer as tuple.
	if expected != nil {
		if expTup, ok := unwrapLazy(expected).(*tsTuple); ok {
			var elems []tsTupleElem
			for i, item := range arr.ElementList {
				var elExp tsType
				if i < len(expTup.Elements) && !expTup.Elements[i].Rest {
					elExp = expTup.Elements[i].Type
				}
				switch it := item.(type) {
				case *ArrayElementExpression:
					elems = append(elems, tsTupleElem{Type: c.checkExpression(it.Expression, env, elExp)})
				case *ArrayElementSpread:
					spT := c.checkExpression(it.Spread, env, nil)
					elems = append(elems, tsTupleElem{Type: spT, Rest: true})
				case *ArrayElementElision:
					elems = append(elems, tsTupleElem{Type: tsUndefined})
				}
			}
			return &tsTuple{Elements: elems, Readonly: expTup.Readonly}
		}
	}

	var elemExpected tsType
	if expected != nil {
		exp := unwrapLazy(expected)
		if expArr, ok := exp.(*tsArray); ok {
			elemExpected = expArr.Element
		} else if expU, ok := exp.(*tsUnion); ok {
			for _, sub := range expU.Types {
				if arrT, ok := unwrapLazy(sub).(*tsArray); ok {
					elemExpected = arrT.Element
					break
				}
			}
		}
	}

	var elemTypes []tsType
	for _, item := range arr.ElementList {
		switch it := item.(type) {
		case *ArrayElementExpression:
			t := c.checkExpression(it.Expression, env, elemExpected)
			if elemExpected == nil {
				t = widenType(t)
			}
			elemTypes = append(elemTypes, t)
		case *ArrayElementSpread:
			spT := c.checkExpression(it.Spread, env, nil)
			elemTypes = append(elemTypes, c.extractIterableElementType(spT, false, it.Spread))
		case *ArrayElementElision:
			elemTypes = append(elemTypes, tsUndefined)
		}
	}
	if len(elemTypes) == 0 {
		if elemExpected != nil {
			return &tsArray{Element: elemExpected}
		}
		return &tsArray{Element: tsNever}
	}
	return &tsArray{Element: makeUnion(elemTypes...)}
}

func expectedPropTypeFrom(expected tsType, propName string) tsType {
	if expected == nil {
		return nil
	}
	expected = unwrapLazy(expected)
	if obj, ok := expected.(*tsObject); ok {
		if p := obj.getProp(propName); p != nil {
			return p.Type
		}
		if obj.StringIndex != nil {
			return obj.StringIndex.ValueType
		}
		return nil
	}
	if u, ok := expected.(*tsUnion); ok {
		var parts []tsType
		for _, sub := range u.Types {
			if pt := expectedPropTypeFrom(sub, propName); pt != nil {
				parts = append(parts, pt)
			}
		}
		if len(parts) > 0 {
			return makeUnion(parts...)
		}
	}
	return nil
}

func (c *tsChecker) checkObjectLiteral(lit *PrimaryExpressionObjectLiteral, env *tsTypeEnv, expected tsType) tsType {
	obj := newTSObject("")
	obj.IsFreshLiteral = true

	if lit.PropertyList == nil {
		return obj
	}
	for _, item := range lit.PropertyList.Items {
		switch prop := item.(type) {
		case *PropertyDefinitionNameAndExpression:
			name := propertyNameDisplay(prop.Name)
			propExp := expectedPropTypeFrom(expected, name)
			valT := c.checkExpression(prop.Expression, env, propExp)
			if !c.activeConstContext && propExp == nil {
				valT = widenType(valT)
			}
			obj.setProp(&tsProp{Name: name, Type: valT, Readonly: c.activeConstContext})
		case *PropertyDefinitionIdentifierReference:
			name := string(prop.IdentifierReference.Identifier)
			valT := c.checkExpression(prop.IdentifierReference, env, nil)
			obj.setProp(&tsProp{Name: name, Type: valT, Readonly: c.activeConstContext})
		case *PropertyDefinitionMethodDefinition:
			def := prop.MethodDefinition
			name := propertyNameDisplay(def.PropertyName)
			formal, body, isAsync, isGen := extractMethodParts(def)
			var ctxSig *tsSignature
			if propExp := expectedPropTypeFrom(expected, name); propExp != nil {
				if fnObj, ok := unwrapLazy(propExp).(*tsObject); ok && len(fnObj.CallSigs) > 0 {
					ctxSig = fnObj.CallSigs[0]
				}
			}
			sig := c.checkFunctionBodyWithMeta(def, formal, body, isAsync, isGen, env, ctxSig)
			if def.Type == MethodDefinitionTypeGet {
				obj.setProp(&tsProp{Name: name, Type: sig.ReturnType, Readonly: true})
			} else if def.Type == MethodDefinitionTypeSet {
				pt := tsType(tsAny)
				if len(sig.Params) > 0 {
					pt = sig.Params[0].Type
				}
				if existing := obj.Properties[name]; existing != nil {
					existing.Readonly = false
				} else {
					obj.setProp(&tsProp{Name: name, Type: pt})
				}
			} else {
				obj.setProp(&tsProp{Name: name, Type: newTSFunctionType(sig)})
			}
		case *PropertyDefinitionSpread:
			spT := unwrapLazy(c.checkExpression(prop.Spread, env, nil))
			if spObj, ok := spT.(*tsObject); ok {
				for _, k := range spObj.PropOrder {
					cp := *spObj.Properties[k]
					obj.setProp(&cp)
				}
				if spObj.StringIndex != nil {
					obj.StringIndex = spObj.StringIndex
				}
			}
			obj.IsFreshLiteral = false
		}
	}
	return obj
}

func (c *tsChecker) checkMemberExpression(mem *MemberExpression, env *tsTypeEnv) tsType {
	objT := c.checkExpression(mem.Member, env, nil)
	switch prop := mem.Property.(type) {
	case *ASTPropertyIdentifier:
		return c.accessProperty(objT, string(prop.Identifier), false, mem)
	case *ASTPropertyPrivateIdentifier:
		return c.accessProperty(objT, string(prop.Identifier), false, mem)
	case *ASTPropertyExpression:
		keyT := c.checkExpression(prop.Expression, env, nil)
		return c.accessComputedProperty(objT, keyT, mem)
	default:
		return tsAny
	}
}

func (c *tsChecker) checkOptionalExpression(opt *OptionalExpression, env *tsTypeEnv) tsType {
	cur := c.checkExpression(opt.Expr, env, nil)
	becameOptional := false
	for _, prop := range opt.Properties {
		if prop.Optional && containsNullish(cur) {
			becameOptional = true
			cur = stripNullish(cur)
			if cur == tsNever {
				return tsUndefined
			}
		} else if prop.Optional {
			becameOptional = true
		}

		switch {
		case prop.Call:
			typeArgs := c.info.CallTypeArgs[prop]
			cur = c.checkCallWithCalleeType(cur, prop.Arguments, typeArgs, env, opt)
		case prop.Identifier != "":
			cur = c.accessProperty(cur, string(prop.Identifier), true, opt)
		case prop.PrivateIdentifier != "":
			cur = c.accessProperty(cur, string(prop.PrivateIdentifier), true, opt)
		case prop.Expression != nil:
			keyT := c.checkExpression(prop.Expression, env, nil)
			cur = c.accessComputedProperty(cur, keyT, opt)
		}
	}
	if becameOptional {
		return makeUnion(cur, tsUndefined)
	}
	return cur
}

func (c *tsChecker) accessProperty(objT tsType, propName string, allowOptionalReceiver bool, node any) tsType {
	objT = unwrapLazy(objT)
	if objT == tsAny {
		return tsAny
	}
	if objT == tsNever {
		return tsNever
	}
	if objT == tsUnknown {
		c.reportNodeError(node, fmt.Sprintf("object is of type 'unknown'; cannot access property %q", propName))
		return tsAny
	}
	if objT == tsNull || objT == tsUndefined || objT == tsVoid {
		if !allowOptionalReceiver {
			c.reportNodeError(node, fmt.Sprintf("object is possibly %q", objT.String()))
		}
		return tsAny
	}
	if u, ok := objT.(*tsUnion); ok {
		if containsNullish(u) && !allowOptionalReceiver {
			c.reportNodeError(node, fmt.Sprintf("object is possibly 'null' or 'undefined'; cannot access property %q", propName))
			return c.accessProperty(stripNullish(u), propName, true, node)
		}
		var results []tsType
		for _, sub := range u.Types {
			if isNullishType(sub) {
				continue
			}
			results = append(results, c.accessProperty(sub, propName, allowOptionalReceiver, node))
		}
		return makeUnion(results...)
	}
	if inter, ok := objT.(*tsIntersection); ok {
		for _, sub := range inter.Types {
			if subObj, ok := unwrapLazy(sub).(*tsObject); ok {
				if p := subObj.getProp(propName); p != nil {
					if p.Optional {
						return makeUnion(p.Type, tsUndefined)
					}
					return p.Type
				}
			}
		}
	}
	if tp, ok := objT.(*tsTypeParam); ok && tp.Constraint != nil {
		return c.accessProperty(tp.Constraint, propName, allowOptionalReceiver, node)
	}
	if obj, ok := objT.(*tsObject); ok {
		if p := obj.getProp(propName); p != nil {
			c.checkMemberAccessibility(p, node)
			if p.Optional {
				return makeUnion(p.Type, tsUndefined)
			}
			return p.Type
		}
		if obj.StringIndex != nil {
			return obj.StringIndex.ValueType
		}
	}
	if bp := lookupBuiltinProperty(objT, propName); bp != nil {
		return bp.Type
	}
	c.reportNodeError(node, fmt.Sprintf("property %q does not exist on type %q", propName, objT.String()))
	return tsAny
}

func (c *tsChecker) accessComputedProperty(objT, keyT tsType, node any) tsType {
	objT = unwrapLazy(objT)
	keyT = unwrapLazy(keyT)
	if objT == tsAny || keyT == tsAny {
		return tsAny
	}
	if objT == tsUnknown {
		c.reportNodeError(node, "object is of type 'unknown'")
		return tsAny
	}
	if containsNullish(objT) {
		c.reportNodeError(node, "object is possibly 'null' or 'undefined'")
		objT = stripNullish(objT)
	}
	if lit, ok := keyT.(*tsLiteral); ok && lit.Kind == tsLitString {
		return c.accessProperty(objT, lit.StringVal, false, node)
	}
	if u, ok := keyT.(*tsUnion); ok {
		var res []tsType
		for _, sub := range u.Types {
			res = append(res, c.accessComputedProperty(objT, sub, node))
		}
		return makeUnion(res...)
	}
	switch v := objT.(type) {
	case *tsArray:
		if !isAssignableTo(keyT, tsNumber) {
			c.reportNodeError(node, fmt.Sprintf("array index must be of type 'number', got %q", keyT.String()))
		}
		return v.Element
	case *tsTuple:
		if lit, ok := keyT.(*tsLiteral); ok && lit.Kind == tsLitNumber && lit.NumberVal >= 0 && lit.NumberVal == math.Trunc(lit.NumberVal) {
			idx := int(lit.NumberVal)
			if idx < len(v.Elements) && !v.Elements[idx].Rest {
				el := v.Elements[idx]
				if el.Optional {
					return makeUnion(el.Type, tsUndefined)
				}
				return el.Type
			}
		}
		if isAssignableTo(keyT, tsNumber) {
			var elems []tsType
			for _, el := range v.Elements {
				if el.Rest {
					if arr, ok := unwrapLazy(el.Type).(*tsArray); ok {
						elems = append(elems, arr.Element)
					}
				} else {
					elems = append(elems, el.Type)
				}
			}
			return makeUnion(elems...)
		}
		c.reportNodeError(node, fmt.Sprintf("tuple index must be of type 'number', got %q", keyT.String()))
		return tsAny
	case *tsPrimitive:
		if v.Kind == tsPrimString && isAssignableTo(keyT, tsNumber) {
			return tsString
		}
	case *tsObject:
		if isAssignableTo(keyT, tsNumber) && v.NumberIndex != nil {
			return v.NumberIndex.ValueType
		}
		if isAssignableTo(keyT, tsString) && v.StringIndex != nil {
			return v.StringIndex.ValueType
		}
		if v.IsEnumObject && isAssignableTo(keyT, tsNumber) && v.NumberIndex != nil {
			return tsString
		}
		if keyT == tsString && len(v.Properties) > 0 && v.StringIndex == nil {
			c.reportNodeError(node, fmt.Sprintf("element implicitly has an 'any' type because type %q has no string index signature", v.String()))
			return tsAny
		}
	case *tsTypeParam:
		if v.Constraint != nil {
			return c.accessComputedProperty(v.Constraint, keyT, node)
		}
	}
	return tsAny
}

func (c *tsChecker) checkMemberAccessibility(prop *tsProp, node any) {
	if prop == nil || prop.Accessibility == tsAccessPublic || prop.OwnerClassID == 0 {
		return
	}
	var currentClass *tsObject
	if len(c.classStack) > 0 {
		currentClass = c.classStack[len(c.classStack)-1]
	}
	if prop.Accessibility == tsAccessPrivate {
		if currentClass == nil || currentClass.ClassID != prop.OwnerClassID {
			c.reportNodeError(node, fmt.Sprintf("property %q is private and only accessible within its declaring class", prop.Name))
		}
	} else if prop.Accessibility == tsAccessProtected {
		if currentClass == nil || !isSubclassOf(currentClass, prop.OwnerClassID) {
			c.reportNodeError(node, fmt.Sprintf("property %q is protected and only accessible within its declaring class and subclasses", prop.Name))
		}
	}
}

func (c *tsChecker) checkCallExpression(call *CallExpression, env *tsTypeEnv) tsType {
	calleeT := c.checkExpression(call.Callee, env, nil)
	typeArgs := c.info.CallTypeArgs[call]
	if call.TemplateLiteral != nil {
		for _, span := range call.TemplateLiteral.Spans {
			if span.Expression != nil {
				c.checkExpression(span.Expression, env, nil)
			}
		}
		if obj, ok := unwrapLazy(calleeT).(*tsObject); ok && len(obj.CallSigs) > 0 {
			sig := obj.CallSigs[0]
			if len(typeArgs) > 0 && len(sig.TypeParams) > 0 {
				resolved := make([]tsType, len(typeArgs))
				for i, n := range typeArgs {
					resolved[i] = c.resolveTypeNode(n, env)
				}
				span, _ := c.info.spanOf(call)
				subst := c.bindExplicitTypeArgs(sig.TypeParams, resolved, span)
				sig = instantiateSignature(sig, subst)
			}
			return sig.ReturnType
		}
		return tsAny
	}
	return c.checkCallWithCalleeType(calleeT, call.Arguments, typeArgs, env, call)
}

func (c *tsChecker) checkCallWithCalleeType(calleeT tsType, args Arguments, typeArgNodes []tsTypeNode, env *tsTypeEnv, node any) tsType {
	calleeT = unwrapLazy(calleeT)
	if calleeT == tsAny {
		for _, arg := range args {
			c.checkArgExpr(arg, env, nil)
		}
		return tsAny
	}
	if containsNullish(calleeT) {
		c.reportNodeError(node, fmt.Sprintf("cannot invoke an object which is possibly 'null' or 'undefined' (type %q)", calleeT.String()))
		calleeT = stripNullish(calleeT)
	}

	obj, ok := calleeT.(*tsObject)
	if !ok || len(obj.CallSigs) == 0 {
		for _, arg := range args {
			c.checkArgExpr(arg, env, nil)
		}
		c.reportNodeError(node, fmt.Sprintf("type %q is not callable", calleeT.String()))
		return tsAny
	}

	return c.resolveAndCheckSignatures(obj.CallSigs, args, typeArgNodes, env, node)
}

func (c *tsChecker) checkNewExpression(ne *NewExpression, env *tsTypeEnv) tsType {
	calleeT := unwrapLazy(c.checkExpression(ne.Callee, env, nil))
	typeArgs := c.info.CallTypeArgs[ne]
	if calleeT == tsAny {
		for _, arg := range ne.Arguments {
			c.checkArgExpr(arg, env, nil)
		}
		return tsAny
	}
	obj, ok := calleeT.(*tsObject)
	if !ok || len(obj.ConstructSigs) == 0 {
		for _, arg := range ne.Arguments {
			c.checkArgExpr(arg, env, nil)
		}
		c.reportNodeError(ne, fmt.Sprintf("type %q is not constructable", calleeT.String()))
		return tsAny
	}
	if obj.IsAbstract {
		c.reportNodeError(ne, fmt.Sprintf("cannot create an instance of an abstract class %q", obj.Name))
		return obj.ConstructSigs[0].ReturnType
	}
	return c.resolveAndCheckSignatures(obj.ConstructSigs, ne.Arguments, typeArgs, env, ne)
}

func (c *tsChecker) checkArgExpr(arg Expression, env *tsTypeEnv, expected tsType) tsType {
	if env == nil {
		return tsAny
	}
	if sp, ok := arg.(*ArgumentSpreadElement); ok {
		return c.checkExpression(sp.Spread, env, expected)
	}
	return c.checkExpression(arg, env, expected)
}

func containsTupleShape(t tsType) bool {
	if t == nil {
		return false
	}
	switch v := unwrapLazy(t).(type) {
	case *tsTuple:
		return true
	case *tsArray:
		return containsTupleShape(v.Element)
	case *tsUnion:
		for _, sub := range v.Types {
			if containsTupleShape(sub) {
				return true
			}
		}
	}
	return false
}

func isUnannotatedCallbackExpr(arg Expression) bool {
	switch a := unwrapParens(arg).(type) {
	case *ArrowFunction, *AsyncArrowFunction, *FunctionExpression, *AsyncFunctionExpression:
		return true
	default:
		_ = a
		return false
	}
}

func (c *tsChecker) resolveAndCheckSignatures(sigs []*tsSignature, args Arguments, typeArgNodes []tsTypeNode, env *tsTypeEnv, node any) tsType {
	hasSpread := false
	for _, a := range args {
		if _, ok := a.(*ArgumentSpreadElement); ok {
			hasSpread = true
			break
		}
	}

	// Select matching overload when multiple signatures exist.
	if len(sigs) > 1 {
		savedLen := len(c.diagnostics)
		for _, sig := range sigs {
			c.diagnostics = c.diagnostics[:savedLen]
			ret := c.checkSingleSignature(sig, args, typeArgNodes, hasSpread, env, node)
			if len(c.diagnostics) == savedLen {
				return ret
			}
		}
		// None matched cleanly: report errors against the first arity-compatible (or first) signature.
		c.diagnostics = c.diagnostics[:savedLen]
		for _, sig := range sigs {
			minArgs := requiredParamCount(sig.Params)
			maxArgs := maxParamCount(sig.Params)
			if hasSpread || (len(args) >= minArgs && (maxArgs < 0 || len(args) <= maxArgs)) {
				return c.checkSingleSignature(sig, args, typeArgNodes, hasSpread, env, node)
			}
		}
	}
	return c.checkSingleSignature(sigs[0], args, typeArgNodes, hasSpread, env, node)
}

func (c *tsChecker) checkSingleSignature(sig *tsSignature, args Arguments, typeArgNodes []tsTypeNode, hasSpread bool, env *tsTypeEnv, node any) tsType {
	span, _ := c.info.spanOf(node)

	// Check arity when no spread arguments are present.
	if !hasSpread {
		minArgs := requiredParamCount(sig.Params)
		maxArgs := maxParamCount(sig.Params)
		if len(args) < minArgs {
			c.reportError(span, fmt.Sprintf("expected at least %d argument(s), but got %d", minArgs, len(args)))
		} else if maxArgs >= 0 && len(args) > maxArgs {
			c.reportError(span, fmt.Sprintf("expected at most %d argument(s), but got %d", maxArgs, len(args)))
		}
	}

	activeSig := sig
	argTypes := make([]tsType, len(args))
	checked := make([]bool, len(args))

	if len(typeArgNodes) > 0 {
		resolvedArgs := make([]tsType, len(typeArgNodes))
		for i, n := range typeArgNodes {
			resolvedArgs[i] = c.resolveTypeNode(n, env)
		}
		if len(sig.TypeParams) > 0 {
			subst := c.bindExplicitTypeArgs(sig.TypeParams, resolvedArgs, span)
			activeSig = instantiateSignature(sig, subst)
		} else {
			c.reportError(span, fmt.Sprintf("expected 0 type arguments, but got %d", len(typeArgNodes)))
		}
	} else if len(sig.TypeParams) > 0 {
		// Two-pass generic inference:
		// Pass 1: evaluate non-callback arguments first so their concrete types
		// establish type parameters (e.g. `mapItems(["a", "b"], s => s.length)`).
		for i, arg := range args {
			if isUnannotatedCallbackExpr(arg) {
				continue
			}
			var pass1Expected tsType
			if _, isArr := unwrapParens(arg).(*ArrayLiteral); isArr {
				if pt := paramTypeAt(sig.Params, i); pt != nil && containsTupleShape(pt) {
					pass1Expected = pt
				}
			}
			argTypes[i] = c.checkArgExpr(arg, env, pass1Expected)
			checked[i] = true
		}
		partialSubst := inferTypeArguments(sig, argTypes)

		// Pass 2: evaluate callback arguments using the partially substituted signature
		// as contextual parameter types.
		contextualSig := instantiateSignature(sig, partialSubst)
		for i, arg := range args {
			if checked[i] {
				continue
			}
			expected := paramTypeAt(contextualSig.Params, i)
			argTypes[i] = c.checkArgExpr(arg, env, expected)
			checked[i] = true
		}

		finalSubst := inferTypeArguments(sig, argTypes)
		// Validate inferred type arguments against constraints.
		for _, tp := range sig.TypeParams {
			if tp.Constraint != nil {
				inferredT := finalSubst[tp.ID]
				constraint := substituteType(tp.Constraint, finalSubst)
				if inferredT != nil && !isAssignableTo(inferredT, constraint) {
					c.reportError(span, fmt.Sprintf("type %q does not satisfy constraint %q for type parameter %q", inferredT.String(), constraint.String(), tp.Name))
				}
			}
		}
		activeSig = instantiateSignature(sig, finalSubst)
	}

	// Evaluate any remaining arguments with contextual types and check assignability.
	for i, arg := range args {
		if sp, ok := arg.(*ArgumentSpreadElement); ok {
			if !checked[i] {
				argTypes[i] = c.checkExpression(sp.Spread, env, nil)
			}
			continue
		}
		expected := paramTypeAt(activeSig.Params, i)
		if !checked[i] {
			argTypes[i] = c.checkExpression(arg, env, expected)
		}
		if expected != nil {
			c.checkAssignabilityWithExcess(arg, argTypes[i], expected, arg)
		}
	}

	if activeSig.ReturnType == nil {
		return tsVoid
	}
	return activeSig.ReturnType
}

func (c *tsChecker) bindExplicitTypeArgs(typeParams []*tsTypeParam, args []tsType, span tsSpan) map[int]tsType {
	minReq := 0
	for _, tp := range typeParams {
		if tp.Default == nil {
			minReq++
		}
	}
	if len(args) < minReq || len(args) > len(typeParams) {
		c.reportError(span, fmt.Sprintf("expected %d-%d type argument(s), but got %d", minReq, len(typeParams), len(args)))
	}
	subst := make(map[int]tsType, len(typeParams))
	for i, tp := range typeParams {
		var arg tsType
		if i < len(args) {
			arg = args[i]
		} else if tp.Default != nil {
			arg = substituteType(tp.Default, subst)
		} else {
			arg = tsAny
		}
		if tp.Constraint != nil {
			constraint := substituteType(tp.Constraint, subst)
			if !isAssignableTo(arg, constraint) {
				c.reportError(span, fmt.Sprintf("type %q does not satisfy constraint %q", arg.String(), constraint.String()))
			}
		}
		subst[tp.ID] = arg
	}
	return subst
}

// MARK: - Operators, Assignments, Excess Properties

func (c *tsChecker) checkUnaryExpression(u *UnaryExpression, env *tsTypeEnv) tsType {
	opT := c.checkExpression(u.Operand, env, nil)
	switch u.Operator {
	case UnaryOperatorTypeof:
		return makeUnion(
			tsStringLit("string"), tsStringLit("number"), tsStringLit("bigint"),
			tsStringLit("boolean"), tsStringLit("symbol"), tsStringLit("undefined"),
			tsStringLit("object"), tsStringLit("function"),
		)
	case UnaryOperatorLogicalNot:
		return tsBoolean
	case UnaryOperatorAddition:
		if !isAssignableTo(opT, tsNumber) && !isAssignableTo(opT, tsString) && opT != tsAny {
			c.reportNodeError(u.Operand, fmt.Sprintf("unary '+' cannot be applied to type %q", opT.String()))
		}
		return tsNumber
	case UnaryOperatorSubtraction:
		if isAssignableTo(opT, tsBigInt) && opT != tsAny {
			return tsBigInt
		}
		if !isAssignableTo(opT, tsNumber) {
			c.reportNodeError(u.Operand, fmt.Sprintf("unary '-' requires a 'number' or 'bigint' operand, got %q", opT.String()))
		}
		return tsNumber
	case UnaryOperatorBitwiseNot:
		if isAssignableTo(opT, tsBigInt) && opT != tsAny {
			return tsBigInt
		}
		if !isAssignableTo(opT, tsNumber) {
			c.reportNodeError(u.Operand, fmt.Sprintf("bitwise '~' requires a 'number' or 'bigint' operand, got %q", opT.String()))
		}
		return tsNumber
	default:
		return tsAny
	}
}

func (c *tsChecker) checkBinaryExpression(bin *ExpressionBinaryExpression, env *tsTypeEnv) tsType {
	l := c.checkExpression(bin.Left, env, nil)
	r := c.checkExpression(bin.Right, env, nil)
	if bin.Operator == BinaryOperatorAddition {
		if l == tsAny || r == tsAny {
			return tsAny
		}
		if isAssignableTo(l, tsString) || isAssignableTo(r, tsString) {
			return tsString
		}
		if isAssignableTo(l, tsNumber) && isAssignableTo(r, tsNumber) {
			return tsNumber
		}
		if isAssignableTo(l, tsBigInt) && isAssignableTo(r, tsBigInt) {
			return tsBigInt
		}
		c.reportNodeError(bin, fmt.Sprintf("operator '+' cannot be applied to types %q and %q", l.String(), r.String()))
		return tsAny
	}

	if l == tsAny || r == tsAny {
		return tsNumber
	}
	if isAssignableTo(l, tsBigInt) && isAssignableTo(r, tsBigInt) {
		return tsBigInt
	}
	if isAssignableTo(l, tsNumber) && isAssignableTo(r, tsNumber) {
		return tsNumber
	}
	c.reportNodeError(bin, fmt.Sprintf("arithmetic operator cannot be applied to types %q and %q", l.String(), r.String()))
	return tsNumber
}

func (c *tsChecker) checkLogicalExpression(log *ExpressionLogicalExpression, env *tsTypeEnv, expected tsType) tsType {
	l := c.checkExpression(log.Left, env, nil)
	thenEnv, elseEnv := c.narrowByCondition(log.Left, env)
	switch log.Operator {
	case LogicalOperatorAnd:
		r := c.checkExpression(log.Right, thenEnv, expected)
		falsyL := narrowFalsy(l)
		if falsyL == tsNever {
			return r
		}
		return makeUnion(falsyL, r)
	case LogicalOperatorOr:
		r := c.checkExpression(log.Right, elseEnv, expected)
		truthyL := narrowTruthy(l)
		if truthyL == tsNever {
			return r
		}
		return makeUnion(truthyL, r)
	case LogicalOperatorNullishCoalescing:
		r := c.checkExpression(log.Right, elseEnv, expected)
		nonNullL := stripNullish(l)
		if !containsNullish(l) && l != tsAny && l != tsUnknown {
			return l
		}
		return makeUnion(nonNullL, r)
	default:
		return tsAny
	}
}

func (c *tsChecker) checkAssignmentExpression(assign *AssignmentExpression, env *tsTypeEnv) tsType {
	lhsExpr := assign.Left.Expression
	lhsT := c.checkExpression(lhsExpr, env, nil)
	c.checkMutationAllowed(lhsExpr, env)

	rhsT := c.checkExpression(assign.Right, env, lhsT)

	switch assign.Operator {
	case AssignmentOperatorAssign:
		c.checkAssignabilityWithExcess(assign.Right, rhsT, lhsT, assign)
		return rhsT
	case AssignmentOperatorAddition:
		if !isAssignableTo(lhsT, tsString) {
			if !(isAssignableTo(lhsT, tsNumber) && isAssignableTo(rhsT, tsNumber)) &&
				!(isAssignableTo(lhsT, tsBigInt) && isAssignableTo(rhsT, tsBigInt)) {
				c.reportNodeError(assign, fmt.Sprintf("operator '+=' cannot be applied to types %q and %q", lhsT.String(), rhsT.String()))
			}
		}
		return lhsT
	case AssignmentOperatorNullishCoalescing:
		c.checkAssignabilityWithExcess(assign.Right, rhsT, lhsT, assign)
		return makeUnion(stripNullish(lhsT), rhsT)
	case AssignmentOperatorAnd, AssignmentOperatorOr:
		c.checkAssignabilityWithExcess(assign.Right, rhsT, lhsT, assign)
		return lhsT
	default:
		if !(isAssignableTo(lhsT, tsNumber) && isAssignableTo(rhsT, tsNumber)) &&
			!(isAssignableTo(lhsT, tsBigInt) && isAssignableTo(rhsT, tsBigInt)) {
			c.reportNodeError(assign, fmt.Sprintf("compound assignment operator cannot be applied to types %q and %q", lhsT.String(), rhsT.String()))
		}
		return lhsT
	}
}

func (c *tsChecker) checkMutationAllowed(target Expression, env *tsTypeEnv) {
	switch e := unwrapParens(target).(type) {
	case *IdentifierReference:
		name := string(e.Identifier)
		if b, ok := env.lookupValue(name); ok && b.Const {
			c.reportNodeError(e, fmt.Sprintf("cannot assign to %q because it is a constant", name))
		}
	case *MemberExpression:
		objT := unwrapLazy(c.checkExpression(e.Member, env, nil))
		inOwnConstructor := len(c.fnStack) > 0 && c.fnStack[len(c.fnStack)-1].isConstructor
		_, isThis := unwrapParens(e.Member).(*PrimaryExpressionThis)

		switch prop := e.Property.(type) {
		case *ASTPropertyIdentifier:
			name := string(prop.Identifier)
			if obj, ok := objT.(*tsObject); ok {
				if p := obj.getProp(name); p != nil && p.Readonly {
					if !(inOwnConstructor && isThis) {
						c.reportNodeError(e, fmt.Sprintf("cannot assign to %q because it is a read-only property", name))
					}
				}
			}
		case *ASTPropertyExpression:
			switch v := objT.(type) {
			case *tsArray:
				if v.Readonly {
					c.reportNodeError(e, "index signature in readonly array only permits reading")
				}
			case *tsTuple:
				if v.Readonly {
					c.reportNodeError(e, "cannot assign to element of a readonly tuple")
				}
			case *tsObject:
				if v.StringIndex != nil && v.StringIndex.Readonly {
					c.reportNodeError(e, "index signature in type only permits reading")
				}
			}
		}
	}
}

func (c *tsChecker) checkAssignabilityWithExcess(srcExpr Expression, srcType, dstType tsType, errNode any) {
	if !isAssignableTo(srcType, dstType) {
		c.reportNodeError(errNode, fmt.Sprintf("type %q is not assignable to type %q", srcType.String(), dstType.String()))
		return
	}
	// Excess property check on fresh object literals assigned to concrete object/interface types.
	if srcObj, ok := unwrapLazy(srcType).(*tsObject); ok && srcObj.IsFreshLiteral {
		c.checkExcessProperties(srcObj, dstType, srcExpr, errNode)
	}
}

func (c *tsChecker) checkExcessProperties(srcObj *tsObject, dstType tsType, srcExpr Expression, errNode any) {
	dstType = unwrapLazy(dstType)
	if dstType == tsAny || dstType == tsUnknown || dstType == tsObjectT {
		return
	}
	if u, ok := dstType.(*tsUnion); ok {
		// Valid if at least one object branch accepts all properties without excess.
		for _, sub := range u.Types {
			if subObj, ok := unwrapLazy(sub).(*tsObject); ok {
				if !hasExcessProps(srcObj, subObj) {
					return
				}
			}
		}
	}
	dstObj, ok := dstType.(*tsObject)
	if !ok {
		return
	}
	if dstObj.StringIndex != nil || (len(dstObj.Properties) == 0 && dstObj.SuperClass == nil) {
		return
	}
	dstProps := dstObj.allProps()
	for _, propName := range srcObj.PropOrder {
		if _, exists := dstProps[propName]; !exists {
			node := errNode
			if lit, ok := unwrapParens(srcExpr).(*PrimaryExpressionObjectLiteral); ok && lit.PropertyList != nil {
				for _, item := range lit.PropertyList.Items {
					if p, ok := item.(*PropertyDefinitionNameAndExpression); ok && propertyNameDisplay(p.Name) == propName {
						node = p
						break
					}
					if p, ok := item.(*PropertyDefinitionIdentifierReference); ok && string(p.IdentifierReference.Identifier) == propName {
						node = p
						break
					}
				}
			}
			c.reportNodeError(node, fmt.Sprintf("object literal may only specify known properties, and %q does not exist in type %q", propName, dstObj.String()))
		}
	}
}

func hasExcessProps(srcObj, dstObj *tsObject) bool {
	if dstObj.StringIndex != nil || (len(dstObj.Properties) == 0 && dstObj.SuperClass == nil) {
		return false
	}
	dstProps := dstObj.allProps()
	for _, propName := range srcObj.PropOrder {
		if _, exists := dstProps[propName]; !exists {
			return true
		}
	}
	return false
}

// MARK: - Type Node Resolution (Full TS Type-Level Evaluator)

func (c *tsChecker) makeTypeParams(decls []*tsTypeParamDecl, env *tsTypeEnv) []*tsTypeParam {
	params := make([]*tsTypeParam, len(decls))
	tpEnv := newTSTypeEnv(env)
	for i, d := range decls {
		tp := &tsTypeParam{
			ID:   c.allocID(),
			Name: d.Name,
		}
		params[i] = tp
		tpEnv.defineType(d.Name, tp)
	}
	for i, d := range decls {
		if d.Constraint != nil {
			params[i].Constraint = c.resolveTypeNode(d.Constraint, tpEnv)
		}
		if d.Default != nil {
			params[i].Default = c.resolveTypeNode(d.Default, tpEnv)
		}
	}
	return params
}

func (c *tsChecker) resolveReturnTypeNode(node tsTypeNode, params []*tsSigParam, env *tsTypeEnv) (tsType, *tsPredicateInfo) {
	if node == nil {
		return nil, nil
	}
	if pred, ok := node.(*tsTypePredicate); ok {
		paramIdx := -1
		if !pred.IsThis {
			for i, p := range params {
				if p.Name == pred.ParamName {
					paramIdx = i
					break
				}
			}
		}
		var targetT tsType
		if pred.Type != nil {
			targetT = c.resolveTypeNode(pred.Type, env)
		}
		info := &tsPredicateInfo{
			Asserts:    pred.Asserts,
			ParamIndex: paramIdx,
			ParamName:  pred.ParamName,
			Target:     targetT,
		}
		if pred.Asserts {
			return tsVoid, info
		}
		return tsBoolean, info
	}
	return c.resolveTypeNode(node, env), nil
}

func (c *tsChecker) resolveTypeNode(node tsTypeNode, env *tsTypeEnv) tsType {
	if node == nil {
		return tsAny
	}
	switch n := node.(type) {
	case *tsKeywordType:
		switch n.Kind {
		case "any":
			return tsAny
		case "unknown":
			return tsUnknown
		case "never":
			return tsNever
		case "void":
			return tsVoid
		case "undefined":
			return tsUndefined
		case "null":
			return tsNull
		case "boolean":
			return tsBoolean
		case "number":
			return tsNumber
		case "string":
			return tsString
		case "bigint":
			return tsBigInt
		case "symbol":
			return tsSymbol
		case "object":
			return tsObjectT
		case "this":
			if len(c.classStack) > 0 {
				return c.classStack[len(c.classStack)-1]
			}
			return tsAny
		default:
			return tsAny
		}
	case *tsLiteralType:
		switch n.Kind {
		case "string":
			return tsStringLit(n.StringVal)
		case "number":
			return tsNumberLit(n.NumberVal)
		case "bigint":
			return tsBigIntLit(n.BigIntVal)
		case "boolean":
			return tsBoolLit(n.BoolVal)
		default:
			return tsAny
		}
	case *tsTemplateLiteralType:
		return c.resolveTemplateLiteralType(n, env)
	case *tsParenthesizedType:
		return c.resolveTypeNode(n.Inner, env)
	case *tsArrayType:
		return &tsArray{Element: c.resolveTypeNode(n.Element, env)}
	case *tsTupleType:
		elems := make([]tsTupleElem, len(n.Elements))
		for i, el := range n.Elements {
			elems[i] = tsTupleElem{
				Label:    el.Label,
				Type:     c.resolveTypeNode(el.Type, env),
				Optional: el.Optional,
				Rest:     el.Rest,
			}
		}
		return &tsTuple{Elements: elems}
	case *tsUnionType:
		parts := make([]tsType, len(n.Types))
		for i, sub := range n.Types {
			parts[i] = c.resolveTypeNode(sub, env)
		}
		return makeUnion(parts...)
	case *tsIntersectionType:
		parts := make([]tsType, len(n.Types))
		for i, sub := range n.Types {
			parts[i] = c.resolveTypeNode(sub, env)
		}
		return makeIntersection(parts...)
	case *tsTypeReference:
		return c.resolveTypeReference(n, env)
	case *tsObjectType:
		obj := newTSObject("")
		c.populateObjectTypeMembers(obj, n.Members, env)
		return obj
	case *tsFunctionType:
		sigEnv := env
		var tps []*tsTypeParam
		if len(n.TypeParams) > 0 {
			tps = c.makeTypeParams(n.TypeParams, env)
			sigEnv = newTSTypeEnv(env)
			for _, tp := range tps {
				sigEnv.defineType(tp.Name, tp)
			}
		}
		var thisT tsType
		if n.ThisType != nil {
			thisT = c.resolveTypeNode(n.ThisType, sigEnv)
		}
		params := make([]*tsSigParam, len(n.Params))
		for i, p := range n.Params {
			params[i] = &tsSigParam{
				Name:     p.Name,
				Type:     c.resolveTypeNode(p.Type, sigEnv),
				Optional: p.Optional,
				Rest:     p.Rest,
			}
		}
		retT, pred := c.resolveReturnTypeNode(n.ReturnType, params, sigEnv)
		sig := &tsSignature{
			TypeParams: tps,
			ThisType:   thisT,
			Params:     params,
			ReturnType: retT,
			Predicate:  pred,
			IsAbstract: n.IsAbstract,
		}
		obj := newTSObject("")
		if n.IsConstructor {
			obj.ConstructSigs = []*tsSignature{sig}
			obj.IsAbstract = n.IsAbstract
		} else {
			obj.CallSigs = []*tsSignature{sig}
		}
		return obj
	case *tsTypeOperator:
		operand := c.resolveTypeNode(n.Operand, env)
		switch n.Operator {
		case "keyof":
			return computeKeyofType(operand)
		case "readonly":
			op := unwrapLazy(operand)
			if arr, ok := op.(*tsArray); ok {
				return &tsArray{Element: arr.Element, Readonly: true}
			}
			if tup, ok := op.(*tsTuple); ok {
				return &tsTuple{Elements: tup.Elements, Readonly: true}
			}
			return mapObjectProperties(op, func(p *tsProp) *tsProp {
				cp := *p
				cp.Readonly = true
				return &cp
			})
		case "unique":
			return tsSymbol
		default:
			return operand
		}
	case *tsTypeQuery:
		return c.resolveTypeQuery(n, env)
	case *tsIndexedAccessType:
		objT := c.resolveTypeNode(n.ObjectType, env)
		idxT := c.resolveTypeNode(n.IndexType, env)
		return computeIndexedAccessType(objT, idxT)
	case *tsConditionalType:
		return c.resolveConditionalType(n, env)
	case *tsMappedType:
		return c.resolveMappedType(n, env)
	case *tsImportType:
		return c.resolveImportType(n, env)
	case *tsInferType:
		if n.Constraint != nil {
			return c.resolveTypeNode(n.Constraint, env)
		}
		return tsAny
	case *tsTypePredicate:
		if n.Asserts {
			return tsVoid
		}
		return tsBoolean
	default:
		return tsAny
	}
}

func (c *tsChecker) resolveTypeReference(ref *tsTypeReference, env *tsTypeEnv) tsType {
	qualified := formatQualifiedName(ref.Name)
	var base tsType
	var found bool

	if base, found = env.lookupType(qualified); !found && len(ref.Name) > 1 {
		// Walk member chain (e.g. `NS.Type` or `Enum.Member`).
		if root, ok := env.lookupType(ref.Name[0]); ok {
			cur := unwrapLazy(root)
			matched := true
			for _, seg := range ref.Name[1:] {
				if obj, ok := cur.(*tsObject); ok {
					if p := obj.getProp(seg); p != nil {
						cur = unwrapLazy(p.Type)
						continue
					}
				}
				matched = false
				break
			}
			if matched {
				base, found = cur, true
			}
		}
	}
	if !found {
		if !c.suppressUnresolved {
			c.reportError(ref.Span, fmt.Sprintf("cannot find type %q", qualified))
		}
		return tsAny
	}

	if gen, ok := base.(*tsGenericType); ok {
		args := make([]tsType, len(ref.TypeArgs))
		for i, a := range ref.TypeArgs {
			args[i] = c.resolveTypeNode(a, env)
		}
		minReq := 0
		for _, tp := range gen.TypeParams {
			if tp.Default == nil {
				minReq++
			}
		}
		if len(args) < minReq || len(args) > len(gen.TypeParams) {
			c.reportError(ref.Span, fmt.Sprintf("generic type %q requires %d-%d type argument(s), got %d", gen.Name, minReq, len(gen.TypeParams), len(args)))
		}
		// Fill defaults and validate constraints.
		fullArgs := make([]tsType, len(gen.TypeParams))
		subst := make(map[int]tsType, len(gen.TypeParams))
		for i, tp := range gen.TypeParams {
			var arg tsType
			if i < len(args) {
				arg = args[i]
			} else if tp.Default != nil {
				arg = substituteType(tp.Default, subst)
			} else {
				arg = tsAny
			}
			if tp.Constraint != nil {
				constraint := substituteType(tp.Constraint, subst)
				if !isAssignableTo(arg, constraint) {
					c.reportError(ref.Span, fmt.Sprintf("type %q does not satisfy constraint %q for type parameter %q", arg.String(), constraint.String(), tp.Name))
				}
			}
			fullArgs[i] = arg
			subst[tp.ID] = arg
		}
		return gen.Instantiate(fullArgs)
	}

	if len(ref.TypeArgs) > 0 {
		c.reportError(ref.Span, fmt.Sprintf("type %q is not generic", qualified))
	}
	return base
}

func (c *tsChecker) resolveTypeQuery(q *tsTypeQuery, env *tsTypeEnv) tsType {
	if len(q.ExprName) == 0 {
		return tsAny
	}
	b, ok := env.lookupValue(q.ExprName[0])
	if !ok {
		c.reportError(q.Span, fmt.Sprintf("cannot find name %q", q.ExprName[0]))
		return tsAny
	}
	cur := b.Type
	for _, seg := range q.ExprName[1:] {
		cur = c.accessProperty(cur, seg, false, nil)
	}
	if len(q.TypeArgs) > 0 {
		cur = c.applyInstantiationTypeArgs(cur, q.TypeArgs, q.Span, env)
	}
	return cur
}

func (c *tsChecker) resolveImportType(imp *tsImportType, env *tsTypeEnv) tsType {
	modExp := c.resolveImportedModuleExports(imp.ModuleSpecifier, imp.Span, true)
	if modExp == nil {
		return tsAny
	}
	if len(imp.Qualifier) == 0 {
		ns := newTSObject(path.Base(imp.ModuleSpecifier))
		for k, v := range modExp.Values {
			ns.setProp(&tsProp{Name: k, Type: v, Readonly: true})
		}
		return ns
	}
	name := imp.Qualifier[0]
	var target tsType
	if t, ok := modExp.Types[name]; ok {
		target = t
	} else if v, ok := modExp.Values[name]; ok {
		target = v
	} else {
		c.reportError(imp.Span, fmt.Sprintf("module %q has no exported member %q", imp.ModuleSpecifier, name))
		return tsAny
	}
	if gen, ok := target.(*tsGenericType); ok && len(imp.TypeArgs) > 0 {
		args := make([]tsType, len(imp.TypeArgs))
		for i, a := range imp.TypeArgs {
			args[i] = c.resolveTypeNode(a, env)
		}
		return gen.Instantiate(args)
	}
	return target
}

func (c *tsChecker) resolveTemplateLiteralType(tmpl *tsTemplateLiteralType, env *tsTypeEnv) tsType {
	resolved := make([]tsType, len(tmpl.Types))
	for i, sub := range tmpl.Types {
		resolved[i] = unwrapLazy(c.resolveTypeNode(sub, env))
	}
	// Expand finite combinations of literal types into exact string literal unions.
	combos := []string{tmpl.Quasis[0]}
	exact := true
	for i, t := range resolved {
		parts, ok := expandTemplatePart(t)
		if !ok || len(combos)*len(parts) > 64 {
			exact = false
			break
		}
		next := make([]string, 0, len(combos)*len(parts))
		for _, prefix := range combos {
			for _, part := range parts {
				next = append(next, prefix+part+tmpl.Quasis[i+1])
			}
		}
		combos = next
	}
	if exact {
		lits := make([]tsType, len(combos))
		for i, s := range combos {
			lits[i] = tsStringLit(s)
		}
		return makeUnion(lits...)
	}
	return &tsTemplateType{Quasis: tmpl.Quasis, Types: resolved}
}

func expandTemplatePart(t tsType) ([]string, bool) {
	t = unwrapLazy(t)
	switch v := t.(type) {
	case *tsLiteral:
		switch v.Kind {
		case tsLitString:
			return []string{v.StringVal}, true
		case tsLitNumber:
			return []string{strconv.FormatFloat(v.NumberVal, 'f', -1, 64)}, true
		case tsLitBigInt:
			return []string{v.BigIntVal}, true
		case tsLitBoolean:
			if v.BoolVal {
				return []string{"true"}, true
			}
			return []string{"false"}, true
		}
	case *tsPrimitive:
		if v.Kind == tsPrimNull {
			return []string{"null"}, true
		}
		if v.Kind == tsPrimUndefined {
			return []string{"undefined"}, true
		}
	case *tsUnion:
		var out []string
		for _, sub := range v.Types {
			parts, ok := expandTemplatePart(sub)
			if !ok {
				return nil, false
			}
			out = append(out, parts...)
		}
		return out, true
	}
	return nil, false
}

func (c *tsChecker) resolveConditionalType(cond *tsConditionalType, env *tsTypeEnv) tsType {
	checkT := unwrapLazy(c.resolveTypeNode(cond.CheckType, env))

	// Distributive conditional types when check type is a naked type parameter
	// substituted with a union.
	if _, isRef := cond.CheckType.(*tsTypeReference); isRef {
		if u, ok := checkT.(*tsUnion); ok {
			var branches []tsType
			for _, sub := range u.Types {
				branches = append(branches, c.evalSingleConditional(sub, cond.ExtendsType, cond.TrueType, cond.FalseType, env))
			}
			return makeUnion(branches...)
		}
		if checkT == tsNever {
			return tsNever
		}
	}
	return c.evalSingleConditional(checkT, cond.ExtendsType, cond.TrueType, cond.FalseType, env)
}

func (c *tsChecker) evalSingleConditional(checkT tsType, extendsNode, trueNode, falseNode tsTypeNode, env *tsTypeEnv) tsType {
	inferBindings := make(map[string]tsType)
	matched := c.matchWithInfer(checkT, extendsNode, env, inferBindings)
	if matched {
		trueEnv := env
		if len(inferBindings) > 0 {
			trueEnv = newTSTypeEnv(env)
			for name, t := range inferBindings {
				trueEnv.defineType(name, t)
			}
		}
		return c.resolveTypeNode(trueNode, trueEnv)
	}
	return c.resolveTypeNode(falseNode, env)
}

func (c *tsChecker) matchWithInfer(checkT tsType, patternNode tsTypeNode, env *tsTypeEnv, bindings map[string]tsType) bool {
	checkT = unwrapLazy(checkT)
	switch p := patternNode.(type) {
	case *tsParenthesizedType:
		return c.matchWithInfer(checkT, p.Inner, env, bindings)
	case *tsInferType:
		if p.Constraint != nil {
			constraint := c.resolveTypeNode(p.Constraint, env)
			if !isAssignableTo(checkT, constraint) {
				return false
			}
		}
		bindings[p.Name] = checkT
		return true
	case *tsArrayType:
		if arr, ok := checkT.(*tsArray); ok {
			return c.matchWithInfer(arr.Element, p.Element, env, bindings)
		}
		return false
	case *tsTupleType:
		if tup, ok := checkT.(*tsTuple); ok && len(tup.Elements) == len(p.Elements) {
			for i := range p.Elements {
				if !c.matchWithInfer(tup.Elements[i].Type, p.Elements[i].Type, env, bindings) {
					return false
				}
			}
			return true
		}
		return false
	case *tsFunctionType:
		obj, ok := checkT.(*tsObject)
		if !ok || len(obj.CallSigs) == 0 {
			return false
		}
		sig := obj.CallSigs[len(obj.CallSigs)-1]
		if !c.matchWithInfer(sig.ReturnType, p.ReturnType, env, bindings) {
			return false
		}
		for i, pp := range p.Params {
			if pp.Rest {
				var restElems []tsTupleElem
				for j := i; j < len(sig.Params); j++ {
					restElems = append(restElems, tsTupleElem{Type: sig.Params[j].Type, Optional: sig.Params[j].Optional, Rest: sig.Params[j].Rest})
				}
				if !c.matchWithInfer(&tsTuple{Elements: restElems}, pp.Type, env, bindings) {
					return false
				}
				break
			}
			if i < len(sig.Params) {
				if !c.matchWithInfer(sig.Params[i].Type, pp.Type, env, bindings) {
					return false
				}
			}
		}
		return true
	case *tsTypeReference:
		refName := formatQualifiedName(p.Name)
		if (refName == "Array" || refName == "ReadonlyArray") && len(p.TypeArgs) == 1 {
			if arr, ok := checkT.(*tsArray); ok {
				return c.matchWithInfer(arr.Element, p.TypeArgs[0], env, bindings)
			}
		}
		if len(p.TypeArgs) > 0 {
			if obj, ok := checkT.(*tsObject); ok && obj.Name == refName && len(obj.TypeArgs) == len(p.TypeArgs) {
				for i := range p.TypeArgs {
					if !c.matchWithInfer(obj.TypeArgs[i], p.TypeArgs[i], env, bindings) {
						return false
					}
				}
				return true
			}
		}
	}
	extT := c.resolveTypeNode(patternNode, env)
	return isAssignableTo(checkT, extT)
}

func (c *tsChecker) resolveMappedType(m *tsMappedType, env *tsTypeEnv) tsType {
	constraintT := unwrapLazy(c.resolveTypeNode(m.Constraint, env))
	obj := newTSObject("")

	// Finite union of literal keys -> materialize concrete properties.
	if keys := extractStringLiteralKeys(constraintT); len(keys) > 0 && isPureStringLiteralUnion(constraintT) {
		for _, k := range keys {
			iterEnv := newTSTypeEnv(env)
			iterEnv.defineType(m.ParamName, tsStringLit(k))

			propName := k
			if m.NameType != nil {
				remapped := unwrapLazy(c.resolveTypeNode(m.NameType, iterEnv))
				if remapped == tsNever {
					continue
				}
				if lit, ok := remapped.(*tsLiteral); ok && lit.Kind == tsLitString {
					propName = lit.StringVal
				}
			}

			valT := c.resolveTypeNode(m.ValueType, iterEnv)
			readonly := m.ReadonlyMod == "+"
			optional := m.OptionalMod == "+"
			obj.setProp(&tsProp{
				Name:     propName,
				Type:     valT,
				Optional: optional,
				Readonly: readonly,
			})
		}
		return obj
	}

	iterEnv := newTSTypeEnv(env)
	iterEnv.defineType(m.ParamName, constraintT)
	valT := c.resolveTypeNode(m.ValueType, iterEnv)
	if m.OptionalMod == "+" {
		valT = makeUnion(valT, tsUndefined)
	}
	if isAssignableTo(constraintT, tsNumber) {
		obj.NumberIndex = &tsIndexSig{ValueType: valT, Readonly: m.ReadonlyMod == "+"}
	} else {
		obj.StringIndex = &tsIndexSig{ValueType: valT, Readonly: m.ReadonlyMod == "+"}
	}
	return obj
}

func (c *tsChecker) populateObjectTypeMembers(obj *tsObject, members []*tsTypeMember, env *tsTypeEnv) {
	for _, m := range members {
		switch m.Kind {
		case tsMemberProperty:
			pt := c.resolveTypeNode(m.Type, env)
			obj.setProp(&tsProp{
				Name:     m.Name,
				Type:     pt,
				Optional: m.Optional,
				Readonly: m.Readonly,
			})
		case tsMemberGetter:
			ret := c.resolveTypeNode(m.ReturnType, env)
			obj.setProp(&tsProp{
				Name:     m.Name,
				Type:     ret,
				Optional: m.Optional,
				Readonly: true,
			})
		case tsMemberSetter:
			pt := tsType(tsAny)
			if len(m.Params) > 0 {
				pt = c.resolveTypeNode(m.Params[0].Type, env)
			}
			if existing := obj.Properties[m.Name]; existing != nil {
				existing.Readonly = false
			} else {
				obj.setProp(&tsProp{Name: m.Name, Type: pt})
			}
		case tsMemberIndex:
			idxT := unwrapLazy(c.resolveTypeNode(m.IndexType, env))
			valT := c.resolveTypeNode(m.Type, env)
			if idxT == tsNumber {
				obj.NumberIndex = &tsIndexSig{ValueType: valT, Readonly: m.Readonly}
			} else {
				obj.StringIndex = &tsIndexSig{ValueType: valT, Readonly: m.Readonly}
			}
		case tsMemberCall, tsMemberConstruct, tsMemberMethod:
			sigEnv := env
			var tps []*tsTypeParam
			if len(m.TypeParams) > 0 {
				tps = c.makeTypeParams(m.TypeParams, env)
				sigEnv = newTSTypeEnv(env)
				for _, tp := range tps {
					sigEnv.defineType(tp.Name, tp)
				}
			}
			var thisT tsType
			if m.ThisType != nil {
				thisT = c.resolveTypeNode(m.ThisType, sigEnv)
			}
			params := make([]*tsSigParam, len(m.Params))
			for i, p := range m.Params {
				params[i] = &tsSigParam{
					Name:     p.Name,
					Type:     c.resolveTypeNode(p.Type, sigEnv),
					Optional: p.Optional,
					Rest:     p.Rest,
				}
			}
			retT, pred := c.resolveReturnTypeNode(m.ReturnType, params, sigEnv)
			sig := &tsSignature{
				TypeParams: tps,
				ThisType:   thisT,
				Params:     params,
				ReturnType: retT,
				Predicate:  pred,
			}
			switch m.Kind {
			case tsMemberCall:
				obj.CallSigs = append(obj.CallSigs, sig)
			case tsMemberConstruct:
				obj.ConstructSigs = append(obj.ConstructSigs, sig)
			case tsMemberMethod:
				if existing := obj.Properties[m.Name]; existing != nil {
					if fnObj, ok := existing.Type.(*tsObject); ok {
						fnObj.CallSigs = append(fnObj.CallSigs, sig)
						continue
					}
				}
				obj.setProp(&tsProp{
					Name:     m.Name,
					Type:     newTSFunctionType(sig),
					Optional: m.Optional,
					Readonly: m.Readonly,
				})
			}
		}
	}
}

func computeKeyofType(t tsType) tsType {
	t = unwrapLazy(t)
	if t == tsAny {
		return makeUnion(tsString, tsNumber, tsSymbol)
	}
	if obj, ok := t.(*tsObject); ok {
		var keys []tsType
		for _, name := range sortedPropNames(obj.allProps()) {
			keys = append(keys, tsStringLit(name))
		}
		if obj.StringIndex != nil {
			keys = append(keys, tsString, tsNumber)
		} else if obj.NumberIndex != nil {
			keys = append(keys, tsNumber)
		}
		return makeUnion(keys...)
	}
	if _, ok := t.(*tsArray); ok {
		return tsNumber
	}
	if tup, ok := t.(*tsTuple); ok {
		var keys []tsType
		for i := range tup.Elements {
			keys = append(keys, tsNumberLit(float64(i)))
		}
		return makeUnion(keys...)
	}
	return tsNever
}

func computeIndexedAccessType(objT, idxT tsType) tsType {
	objT = unwrapLazy(objT)
	idxT = unwrapLazy(idxT)
	if u, ok := idxT.(*tsUnion); ok {
		var parts []tsType
		for _, sub := range u.Types {
			parts = append(parts, computeIndexedAccessType(objT, sub))
		}
		return makeUnion(parts...)
	}
	if u, ok := objT.(*tsUnion); ok {
		var parts []tsType
		for _, sub := range u.Types {
			parts = append(parts, computeIndexedAccessType(sub, idxT))
		}
		return makeUnion(parts...)
	}
	switch v := objT.(type) {
	case *tsArray:
		if isAssignableTo(idxT, tsNumber) {
			return v.Element
		}
	case *tsTuple:
		if lit, ok := idxT.(*tsLiteral); ok && lit.Kind == tsLitNumber && lit.NumberVal >= 0 && lit.NumberVal == math.Trunc(lit.NumberVal) {
			i := int(lit.NumberVal)
			if i < len(v.Elements) {
				if v.Elements[i].Optional {
					return makeUnion(v.Elements[i].Type, tsUndefined)
				}
				return v.Elements[i].Type
			}
		}
		if isAssignableTo(idxT, tsNumber) {
			var parts []tsType
			for _, el := range v.Elements {
				parts = append(parts, el.Type)
			}
			return makeUnion(parts...)
		}
	case *tsObject:
		if lit, ok := idxT.(*tsLiteral); ok && lit.Kind == tsLitString {
			if p := v.getProp(lit.StringVal); p != nil {
				if p.Optional {
					return makeUnion(p.Type, tsUndefined)
				}
				return p.Type
			}
		}
		if isAssignableTo(idxT, tsNumber) && v.NumberIndex != nil {
			return v.NumberIndex.ValueType
		}
		if isAssignableTo(idxT, tsString) && v.StringIndex != nil {
			return v.StringIndex.ValueType
		}
	}
	return tsAny
}

func sortedMapKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	for i := 0; i < len(keys); i++ {
		for j := i + 1; j < len(keys); j++ {
			if keys[j] < keys[i] {
				keys[i], keys[j] = keys[j], keys[i]
			}
		}
	}
	return keys
}
