package migrate

type node interface {
	nodeStart() int
	nodeEnd() int
}

type stmt interface {
	node
	stmtMarker()
}

type expr interface {
	node
	exprMarker()
}

type pattern interface {
	node
	patternMarker()
}

type baseNode struct {
	start int
	end   int
}

func (b baseNode) nodeStart() int { return b.start }
func (b baseNode) nodeEnd() int   { return b.end }

// Program is the root AST node.
type Program struct {
	baseNode
	body  []stmt
	scope *scopeInfo
}

// Statements

type BlockStmt struct {
	baseNode
	body []stmt
}

func (*BlockStmt) stmtMarker() {}

type VarDeclarator struct {
	baseNode
	id   pattern
	init expr
}

type VarDeclStmt struct {
	baseNode
	kind         string // "var", "let", "const"
	kindEnd      int    // byte offset immediately after the keyword token
	declarations []*VarDeclarator
	hoistAll     bool
}

func (*VarDeclStmt) stmtMarker() {}

type FuncDecl struct {
	baseNode
	async       bool
	generator   bool
	id          *IdentExpr
	params      []pattern
	paramsStart int // byte offset of '('
	paramsEnd   int // byte offset of ')' + 1
	body        *BlockStmt
	fnInfo      *funcInfo
	scope       *scopeInfo
}

func (*FuncDecl) stmtMarker() {}

type ClassDecl struct {
	baseNode
	id         *IdentExpr
	superClass expr
	body       *ClassBody
}

func (*ClassDecl) stmtMarker() {}

type ClassBody struct {
	baseNode
	elements []classElement
}

type classElement struct {
	baseNode
	isStatic   bool
	isMethod   bool
	isComputed bool
	isBlock    bool
	key        expr
	value      expr // *FuncExpr for methods, init expr for fields
	block      *BlockStmt
}

type IfStmt struct {
	baseNode
	test       expr
	consequent stmt
	alternate  stmt
}

func (*IfStmt) stmtMarker() {}

type ForStmt struct {
	baseNode
	init     node // *VarDeclStmt or expr or nil
	test     expr
	update   expr
	body     stmt
	varHoist bool
}

func (*ForStmt) stmtMarker() {}

type ForInStmt struct {
	baseNode
	left      node // *VarDeclStmt or pattern/expr
	leftStart int
	leftEnd   int
	right     expr
	body      stmt
	declKind  string // "var", "let", "const", or ""
	hoistVar  bool
}

func (*ForInStmt) stmtMarker() {}

type ForOfStmt struct {
	baseNode
	await bool
	left  node
	right expr
	body  stmt
}

func (*ForOfStmt) stmtMarker() {}

type WhileStmt struct {
	baseNode
	test expr
	body stmt
}

func (*WhileStmt) stmtMarker() {}

type DoWhileStmt struct {
	baseNode
	body stmt
	test expr
}

func (*DoWhileStmt) stmtMarker() {}

type SwitchCase struct {
	baseNode
	test       expr // nil for default
	consequent []stmt
}

type SwitchStmt struct {
	baseNode
	discriminant expr
	cases        []*SwitchCase
}

func (*SwitchStmt) stmtMarker() {}

type CatchClause struct {
	baseNode
	param pattern
	body  *BlockStmt
}

type TryStmt struct {
	baseNode
	block     *BlockStmt
	handler   *CatchClause
	finalizer *BlockStmt
}

func (*TryStmt) stmtMarker() {}

type WithStmt struct {
	baseNode
	object expr
	body   stmt
}

func (*WithStmt) stmtMarker() {}

type LabeledStmt struct {
	baseNode
	label string
	body  stmt
}

func (*LabeledStmt) stmtMarker() {}

type ReturnStmt struct {
	baseNode
	argument expr
}

func (*ReturnStmt) stmtMarker() {}

type ThrowStmt struct {
	baseNode
	argument expr
}

func (*ThrowStmt) stmtMarker() {}

type BreakStmt struct {
	baseNode
	label string
}

func (*BreakStmt) stmtMarker() {}

type ContinueStmt struct {
	baseNode
	label string
}

func (*ContinueStmt) stmtMarker() {}

type DebuggerStmt struct {
	baseNode
}

func (*DebuggerStmt) stmtMarker() {}

type EmptyStmt struct {
	baseNode
}

func (*EmptyStmt) stmtMarker() {}

type ExprStmt struct {
	baseNode
	expression expr
}

func (*ExprStmt) stmtMarker() {}

type ImportDecl struct {
	baseNode
}

func (*ImportDecl) stmtMarker() {}

type ExportDecl struct {
	baseNode
	declaration stmt // optional inner declaration (var/func/class)
}

func (*ExportDecl) stmtMarker() {}

// Expressions

type IdentExpr struct {
	baseNode
	name      string
	renameTo  string // set for duplicate params or arguments -> __cmArgs
	isPrivate bool
}

func (*IdentExpr) exprMarker() {}

type litKind int

const (
	litString litKind = iota
	litNumber
	litBigInt
	litRegExp
	litBool
	litNull
	litThis
	litSuper
)

type LiteralExpr struct {
	baseNode
	kind             litKind
	raw              string
	normalized       string
	octalEscapeCount int
	octalLiteral     bool
}

func (*LiteralExpr) exprMarker() {}

type TemplateExpr struct {
	baseNode
	expressions []expr
}

func (*TemplateExpr) exprMarker() {}

type ArrayExpr struct {
	baseNode
	elements []expr // may contain nil for elisions
}

func (*ArrayExpr) exprMarker() {}

type ObjectProp struct {
	baseNode
	isSpread    bool
	isMethod    bool
	isShorthand bool
	isComputed  bool
	isProto     bool
	key         expr
	value       expr
}

type ObjectExpr struct {
	baseNode
	properties []*ObjectProp
	hasProto   bool
}

func (*ObjectExpr) exprMarker() {}

type FuncExpr struct {
	baseNode
	async       bool
	generator   bool
	id          *IdentExpr
	params      []pattern
	paramsStart int
	paramsEnd   int
	body        *BlockStmt
	isMethod    bool
	fnInfo      *funcInfo
	scope       *scopeInfo
}

func (*FuncExpr) exprMarker() {}

type ArrowExpr struct {
	baseNode
	async       bool
	params      []pattern
	paramsStart int
	paramsEnd   int
	body        node // *BlockStmt or expr
	scope       *scopeInfo
}

func (*ArrowExpr) exprMarker() {}

type ClassExpr struct {
	baseNode
	id         *IdentExpr
	superClass expr
	body       *ClassBody
}

func (*ClassExpr) exprMarker() {}

type ParenExpr struct {
	baseNode
	expression expr
}

func (*ParenExpr) exprMarker() {}

type MemberExpr struct {
	baseNode
	object   expr
	property expr // *IdentExpr if !computed, arbitrary expr if computed
	computed bool
	optional bool
}

func (*MemberExpr) exprMarker() {}

type CallExpr struct {
	baseNode
	callee    expr
	args      []expr
	isNew     bool
	optional  bool
	hasParens bool
	// replaceWith is set for special rewrites like Function('return this')() -> globalThis.
	replaceWith string
}

func (*CallExpr) exprMarker() {}

type TaggedTemplateExpr struct {
	baseNode
	tag   expr
	quasi *TemplateExpr
}

func (*TaggedTemplateExpr) exprMarker() {}

type UnaryExpr struct {
	baseNode
	operator   string // "!", "~", "+", "-", "typeof", "void", "delete", "await"
	opEnd      int
	argument   expr
	skipCompat bool // set when parent ==/!= handles typeof check directly
}

func (*UnaryExpr) exprMarker() {}

type UpdateExpr struct {
	baseNode
	operator string // "++", "--"
	prefix   bool
	argument expr
}

func (*UpdateExpr) exprMarker() {}

type BinaryExpr struct {
	baseNode
	operator string
	opStart  int
	opEnd    int
	left     expr
	right    expr
}

func (*BinaryExpr) exprMarker() {}

type AssignExpr struct {
	baseNode
	operator string
	left     node // expr or pattern
	right    expr
}

func (*AssignExpr) exprMarker() {}

type ConditionalExpr struct {
	baseNode
	test       expr
	consequent expr
	alternate  expr
}

func (*ConditionalExpr) exprMarker() {}

type SequenceExpr struct {
	baseNode
	expressions []expr
}

func (*SequenceExpr) exprMarker() {}

type YieldExpr struct {
	baseNode
	delegate bool
	argument expr
}

func (*YieldExpr) exprMarker() {}

type SpreadExpr struct {
	baseNode
	argument expr
}

func (*SpreadExpr) exprMarker() {}

type MetaPropExpr struct {
	baseNode
	meta     string
	property string
}

func (*MetaPropExpr) exprMarker() {}

// Patterns

type IdentPattern struct {
	baseNode
	name     string
	renameTo string
}

func (*IdentPattern) patternMarker() {}

type ArrayPattern struct {
	baseNode
	elements []pattern // may contain nil for elisions
}

func (*ArrayPattern) patternMarker() {}

type ObjectPatternProp struct {
	baseNode
	isSpread    bool
	isComputed  bool
	isShorthand bool
	key         expr
	value       pattern
}

type ObjectPattern struct {
	baseNode
	properties []*ObjectPatternProp
}

func (*ObjectPattern) patternMarker() {}

type AssignPattern struct {
	baseNode
	left  pattern
	right expr
}

func (*AssignPattern) patternMarker() {}

type RestPattern struct {
	baseNode
	argument pattern
}

func (*RestPattern) patternMarker() {}
