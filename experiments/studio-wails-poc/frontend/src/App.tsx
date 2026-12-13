import './App.css'
import { Button, Field, Surface } from './components'

function App() {
  return (
    <main className="shell">
      <header>
        <h1>Studio, con Aurora</h1>
        <p className="summary">Tokens semánticos y componentes accesibles.</p>
      </header>
      <Surface aria-labelledby="preview-title">
        <h2 id="preview-title">Componentes base</h2>
        <div className="component-list">
          <Field id="workspace-name" label="Nombre del espacio" defaultValue="Mi espacio" />
          <Field id="workspace-error" label="Ejemplo de error" error="Revisa este campo." />
          <Field id="workspace-disabled" label="Deshabilitado" defaultValue="No disponible" disabled />
        </div>
        <div className="actions">
          <Button type="button">Acción</Button>
          <Button type="button" variant="secondary">Secundaria</Button>
          <Button type="button" disabled>Deshabilitado</Button>
        </div>
      </Surface>
      <footer>Aurora predeterminado · sin preferencias de usuario</footer>
    </main>
  )
}

export default App
