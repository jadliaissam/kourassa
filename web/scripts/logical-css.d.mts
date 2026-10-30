export type SourceKind = 'ts' | 'css'
export function kindOf(file: string): SourceKind | null
export function stripComments(source: string, kind: SourceKind): string
export function findPhysical(source: string, kind: SourceKind): string[]
export function scanTree(root: string): string[]
