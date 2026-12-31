export function paletteOptionID(panelID: string, commandID: string): string {
  return `${panelID}-chat-option-${commandID}`
}

export function activePaletteDescendant(
  options: readonly { id: string }[],
  activeIndex: number,
  visible: boolean,
  panelID = 'chat',
): string | undefined {
  if (!visible || options.length === 0) return undefined
  const index = ((activeIndex % options.length) + options.length) % options.length
  return paletteOptionID(panelID, options[index].id)
}