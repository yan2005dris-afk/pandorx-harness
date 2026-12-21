// Catálogo de mensajes de Studio. Las claves son estables y tipadas: añadir un
// idioma exige completar todas las claves del español.
export const languages = ['es', 'en'] as const

export type Language = (typeof languages)[number]

export const languageLabels: Record<Language, string> = { es: 'Español', en: 'English' }

const es = {
  'shell.brandHome': 'Studio, inicio',
  'shell.skipContent': 'Saltar al contenido',
  'shell.nav': 'Navegación principal',
  'shell.settings': 'Ajustes',
  'shell.demo': 'Demo · datos ficticios',
  'shell.statusbar': 'Studio · prototipo navegable · datos de demostración salvo conexión real por IPC',
  'nav.overview': 'Resumen',
  'nav.tasks': 'Tareas',
  'nav.events': 'Eventos',
  'nav.chat': 'Chat',
  'nav.providers': 'Proveedores',
  'nav.capabilities': 'Capacidades',
  'section.overview.description': 'Un punto de partida claro para tu espacio de Studio.',
  'section.tasks.description': 'Organiza y consulta las tareas del tablero.',
  'section.events.description': 'Observa eventos durables y conexiones de suscripción.',
  'section.chat.description': 'Lee las conversaciones del proyecto abierto, sin enviar mensajes.',
  'section.providers.description': 'Un espacio reservado para futuras conexiones de proveedores.',
  'section.capabilities.description': 'Un espacio reservado para descubrir capacidades.',
  'chat.title': 'Conversaciones del proyecto',
  'chat.readOnly': 'SOLO LECTURA',
  'chat.noProject': 'Abre un proyecto para ver sus conversaciones.',
  'chat.empty': 'El proyecto abierto no tiene conversaciones.',
  'chat.loading': 'Cargando conversaciones…',
  'chat.error': 'No se pudieron cargar las conversaciones.',
  'chat.sender': 'Remitente',
  'chat.selection': 'Selecciona una conversación de la lista para leer sus mensajes.',
  'chat.messagesLoading': 'Cargando mensajes…',
  'chat.messagesEmpty': 'Esta conversación no tiene mensajes.',
  'chat.messagesError': 'No se pudieron cargar los mensajes.',
  'chat.composeNote': 'El envío de mensajes necesita su contrato y llegará en un PR posterior.',
  'workspace.open': 'Abrir carpeta…',
  'workspace.change': 'Cambiar carpeta…',
  'workspace.close': 'Cerrar proyecto',
  'settings.language': 'Idioma',
  'settings.languageHint': 'Se guarda en este navegador y se aplica al instante.',
} as const

export type MessageKey = keyof typeof es

const en: Record<MessageKey, string> = {
  'shell.brandHome': 'Studio, home',
  'shell.skipContent': 'Skip to content',
  'shell.nav': 'Main navigation',
  'shell.settings': 'Settings',
  'shell.demo': 'Demo · sample data',
  'shell.statusbar': 'Studio · navigable prototype · sample data unless connected over IPC',
  'nav.overview': 'Overview',
  'nav.tasks': 'Tasks',
  'nav.events': 'Events',
  'nav.chat': 'Chat',
  'nav.providers': 'Providers',
  'nav.capabilities': 'Capabilities',
  'section.overview.description': 'A clear starting point for your Studio space.',
  'section.tasks.description': 'Organize and browse the board tasks.',
  'section.events.description': 'Watch durable events and subscription connections.',
  'section.chat.description': 'Read the conversations of the opened project without sending messages.',
  'section.providers.description': 'A reserved space for future provider connections.',
  'section.capabilities.description': 'A reserved space for discovering capabilities.',
  'chat.title': 'Project conversations',
  'chat.readOnly': 'READ ONLY',
  'chat.noProject': 'Open a project to see its conversations.',
  'chat.empty': 'The opened project has no conversations.',
  'chat.loading': 'Loading conversations…',
  'chat.error': 'The conversations could not be loaded.',
  'chat.sender': 'Sender',
  'chat.selection': 'Select a conversation from the list to read its messages.',
  'chat.messagesLoading': 'Loading messages…',
  'chat.messagesEmpty': 'This conversation has no messages.',
  'chat.messagesError': 'The messages could not be loaded.',
  'chat.composeNote': 'Sending messages needs its contract and will arrive in a later PR.',
  'workspace.open': 'Open folder…',
  'workspace.change': 'Change folder…',
  'workspace.close': 'Close project',
  'settings.language': 'Language',
  'settings.languageHint': 'Saved in this browser and applied immediately.',
}

export const messages: Record<Language, Record<MessageKey, string>> = { es, en }
