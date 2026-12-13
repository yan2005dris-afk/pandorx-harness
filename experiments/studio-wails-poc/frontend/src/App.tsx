import './App.css'

function App() {
  return (
    <main className="shell">
      <header>
        <p className="eyebrow">Prueba técnica · U01</p>
        <h1>Wails + React</h1>
        <p className="summary">Studio · shell de escritorio</p>
      </header>

      <section className="surface" aria-label="PoC de ventana nativa">
        <span className="version">Wails v3.0.0</span>
        <h2>Ventana de prueba</h2>
        <p>Redimensiona o cambia el foco de esta ventana para evaluar el shell nativo.</p>
      </section>

      <footer>React + TypeScript · sin backend, IPC ni servicios</footer>
    </main>
  )
}

export default App
