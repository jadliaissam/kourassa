/// <reference types="vite/client" />

interface ImportMetaEnv {
  /** Git sha of the web build (Docker build arg REVISION); unset in dev. */
  readonly VITE_REVISION?: string
}

interface ImportMeta {
  readonly env: ImportMetaEnv
}

/** The release number from package.json (vite define). */
declare const __APP_VERSION__: string
