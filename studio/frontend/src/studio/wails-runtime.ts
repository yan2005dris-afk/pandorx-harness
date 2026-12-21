import { Call } from '@wailsio/runtime'

// hasWailsRuntime distingue la webview de escritorio de un navegador normal: el
// lado nativo de Wails inyecta su entorno en window._wails, mientras que el
// runtime de npm solo crea un objeto vacío en el navegador.
export function hasWailsRuntime(): boolean {
  const wails = (globalThis as { _wails?: { environment?: unknown } })._wails
  return Boolean(wails?.environment)
}

// callByName invoca un método Go enlazado por su nombre cualificado
// (main.Service.Método), la superficie de binding de Wails v3.
export function callByName<T>(method: string, ...args: unknown[]): Promise<T> {
  return Call.ByName(method, ...args) as Promise<T>
}
