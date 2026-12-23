import ts from 'typescript'
import { expect, it } from 'vitest'

const files = import.meta.glob<string>(['./**/*.{ts,tsx}', '../e2e/*.ts', '../*.config.ts', '!./**/schema.d.ts'], { query: '?raw', import: 'default', eager: true })

/** Whether this is something with a name that a doc comment can describe, and not a step inside a function. */
const describable = (node: ts.Node) =>
  ts.isSourceFile(node.parent) ||
  ts.isModuleBlock(node.parent) ||
  ts.isTypeElement(node) || ts.isClassElement(node) || ts.isPropertyAssignment(node) || ts.isEnumMember(node)

/** Every comment that is not the doc comment of a declaration, and every `any`. */
function flaws(path: string, text: string) {
  const source = ts.createSourceFile(path, text, ts.ScriptTarget.Latest, true)
  const comments = new Set<number>()
  const docs = new Set<number>()
  const untyped = new Set<number>()
  const visit = (node: ts.Node) => {
    if (ts.isJSDoc(node)) {
      if (describable(node.parent)) docs.add(node.pos)
      return
    }
    if (node.kind === ts.SyntaxKind.AnyKeyword) untyped.add(node.getStart(source))
    if (!ts.isJsxText(node)) {
      const around = [ts.getLeadingCommentRanges(text, node.getFullStart()), ts.getTrailingCommentRanges(text, node.end)]
      around.flatMap((ranges) => ranges ?? []).forEach(({ pos }) => comments.add(pos))
    }
    node.getChildren(source).forEach(visit)
  }
  visit(source)
  const inline = [...comments].filter((pos) => !docs.has(pos) && !text.startsWith('/// <reference', pos))
  return [...inline, ...untyped].map((pos) => `${path}:${source.getLineAndCharacterOfPosition(pos).line + 1}`)
}

it('D-175: the check finds inline comments and any, and accepts doc comments', () => {
  expect(flaws('a.tsx', 'const a: any = 1 // no\nfunction b() {\n  /** no */\n  const c = <p>{/* no */}</p>\n}\n')).toHaveLength(4)
  expect(flaws('a.ts', '/** Yes. */\nexport type A = {\n  /** Yes. */\n  b: string\n}\n')).toEqual([])
})

it('D-175: comments in the UI are doc comments, and nothing is typed any', () => {
  expect(Object.keys(files).length).toBeGreaterThan(100)
  expect(Object.entries(files).flatMap(([path, text]) => flaws(path, text))).toEqual([])
})
