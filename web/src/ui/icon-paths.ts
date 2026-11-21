/**
 * The icon set (UX0-T04): 24x24 line icons drawn with a 1.8 stroke, as the
 * artboards draw them (1 241 of their 1 278 inline icons; the rest are 2.0).
 * The geometry is copied from the artboards' inline SVGs
 * (docs/ui-redesign/mockups/, 84 distinct glyphs, the two "more" dot sizes
 * merged), with circles and rects written as path commands so each icon is
 * one path. A string is a stroked path; `fill` is a filled part (the play
 * triangle, the target's centre). The comment gives the artboard uses and
 * the sizes drawn (px). Directional icons (chevronLeft/Right, arrowBack,
 * reply, logout) are drawn left-to-right: pass `mirror` to flip them in RTL.
 */
export const ICONS = {
  alertTriangle: 'M12 9v4M12 17h.01M10.3 3.9 1.8 18a2 2 0 0 0 1.7 3h17a2 2 0 0 0 1.7-3L13.7 3.9a2 2 0 0 0-3.4 0Z', // 24 uses, 14 artboards, 11/12/13/15/17/18/20
  archive: 'M4 4h16a1 1 0 0 1 1 1v3a1 1 0 0 1 -1 1h-16a1 1 0 0 1 -1 -1v-3a1 1 0 0 1 1 -1ZM5 9v10a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V9M10 13h4', // 22 uses, 4 artboards, 16/17
  ban: 'M3 12a9 9 0 1 0 18 0a9 9 0 1 0 -18 0M5.6 5.6l12.8 12.8', // 2 uses, 2 artboards, 17/18
  bell: 'M6 8a6 6 0 1 1 12 0c0 7 3 9 3 9H3s3-2 3-9M10.3 21a1.9 1.9 0 0 0 3.4 0', // 2 uses, 2 artboards, 18/19
  bold: 'M7 5h6a3.5 3.5 0 0 1 0 7H7zM7 12h7a3.5 3.5 0 0 1 0 7H7z', // 3 uses, 3 artboards, 16
  brackets: 'M8 9l-4 3 4 3M16 9l4 3-4 3', // 5 uses, 4 artboards, 14/16
  building: 'M3 21h18M5 21V8l7-5 7 5v13M9 21v-6h6v6', // 1 uses, 1 artboards, 16
  calendar: 'M5 5h14a2 2 0 0 1 2 2v12a2 2 0 0 1 -2 2h-14a2 2 0 0 1 -2 -2v-12a2 2 0 0 1 2 -2ZM3 10h18M8 3v4M16 3v4', // 23 uses, 12 artboards, 13/14/15/16/19/20
  caretDown: 'M7 10l5 5 5-5', // 1 uses, 1 artboards, 14
  check: 'M20 6 9 17l-5-5', // 100 uses, 22 artboards, 11/12/13/14/15/16/17/18
  checkSquare: 'M7 4h10a3 3 0 0 1 3 3v10a3 3 0 0 1 -3 3h-10a3 3 0 0 1 -3 -3v-10a3 3 0 0 1 3 -3ZM8 12l3 3 5-6', // 14 uses, 9 artboards, 13/14/15/17/18
  chevronDown: 'M6 9l6 6 6-6', // 47 uses, 15 artboards, 13/14/15/16/17/18
  chevronLeft: 'M15 18l-6-6 6-6', // 48 uses, 43 artboards, 15/16/17/20/22
  chevronRight: 'M9 18l6-6-6-6', // 37 uses, 19 artboards, 15/16/17/18/20
  chevronUp: 'M18 15l-6-6-6 6', // 1 uses, 1 artboards, 16
  classes: 'M4 19.5V5a2 2 0 0 1 2-2h14v15H6.5A2.5 2.5 0 0 0 4 20.5 2.5 2.5 0 0 0 6.5 23H20v-5', // 3 uses, 3 artboards, 14/20
  clipboardCheck: 'M7 4h10a2 2 0 0 1 2 2v13a2 2 0 0 1 -2 2h-10a2 2 0 0 1 -2 -2v-13a2 2 0 0 1 2 -2ZM9 3h6v3H9zM9 14l2 2 4-4', // 2 uses, 2 artboards, 20/22
  clock: 'M3 12a9 9 0 1 0 18 0a9 9 0 1 0 -18 0M12 7v5l3 2', // 12 uses, 6 artboards, 13/15/16/18/28
  close: 'M6 6l12 12M18 6 6 18', // 25 uses, 13 artboards, 14/16/18/20
  cloze: 'M3 12h4M17 12h4M10 9h4a1 1 0 0 1 1 1v4a1 1 0 0 1 -1 1h-4a1 1 0 0 1 -1 -1v-4a1 1 0 0 1 1 -1Z', // 12 uses, 9 artboards, 13/14/15/16/17/18
  code: 'M8 9l-4 3 4 3M16 9l4 3-4 3M13.5 6l-3 12', // 13 uses, 10 artboards, 13/14/15/16/17/18/22
  copy: 'M11 9h8a2 2 0 0 1 2 2v8a2 2 0 0 1 -2 2h-8a2 2 0 0 1 -2 -2v-8a2 2 0 0 1 2 -2ZM5 15H4a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1h10a1 1 0 0 1 1 1v1', // 27 uses, 8 artboards, 11/15/16
  dashboard: 'M4.5 3h4a1.5 1.5 0 0 1 1.5 1.5v6a1.5 1.5 0 0 1 -1.5 1.5h-4a1.5 1.5 0 0 1 -1.5 -1.5v-6a1.5 1.5 0 0 1 1.5 -1.5ZM15.5 3h4a1.5 1.5 0 0 1 1.5 1.5v2a1.5 1.5 0 0 1 -1.5 1.5h-4a1.5 1.5 0 0 1 -1.5 -1.5v-2a1.5 1.5 0 0 1 1.5 -1.5ZM15.5 12h4a1.5 1.5 0 0 1 1.5 1.5v6a1.5 1.5 0 0 1 -1.5 1.5h-4a1.5 1.5 0 0 1 -1.5 -1.5v-6a1.5 1.5 0 0 1 1.5 -1.5ZM4.5 16h4a1.5 1.5 0 0 1 1.5 1.5v2a1.5 1.5 0 0 1 -1.5 1.5h-4a1.5 1.5 0 0 1 -1.5 -1.5v-2a1.5 1.5 0 0 1 1.5 -1.5Z', // 2 uses, 2 artboards, 20/22
  download: 'M12 4v12M7 11l5 5 5-5M4 16v3a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-3', // 11 uses, 11 artboards, 16/20
  expand: 'M8 3H5a2 2 0 0 0-2 2v3M16 3h3a2 2 0 0 1 2 2v3M8 21H5a2 2 0 0 1-2-2v-3M16 21h3a2 2 0 0 0 2-2v-3', // 5 uses, 5 artboards, 15/16/17
  eye: 'M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12ZM9 12a3 3 0 1 0 6 0a3 3 0 1 0 -6 0', // 31 uses, 8 artboards, 12/13/14/15/16/20
  eyeOff: 'M3 3l18 18M10.6 5.1A10 10 0 0 1 12 5c6.5 0 10 7 10 7a17 17 0 0 1-3.2 4M6.6 6.6A17 17 0 0 0 2 12s3.5 7 10 7a9.7 9.7 0 0 0 5.4-1.6', // 9 uses, 2 artboards, 12/13/14/15
  file: 'M14 3H6a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V9ZM14 3v6h6', // 29 uses, 13 artboards, 11/13/14/16/17/18/19/20
  fileText: 'M14 3H6a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V9ZM14 3v6h6M8 13h8M8 17h5', // 13 uses, 3 artboards, 13/16/17/19/20
  flag: 'M5 21V4M5 4h11l-2 4 2 4H5', // 1 uses, 1 artboards, 18
  folder: 'M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2Z', // 1 uses, 1 artboards, 22
  formula: 'M4 6h16M4 12h7M14 12l6 6M20 12l-6 6M4 18h7', // 3 uses, 3 artboards, 16
  grades: 'M5 4h14a2 2 0 0 1 2 2v12a2 2 0 0 1 -2 2h-14a2 2 0 0 1 -2 -2v-12a2 2 0 0 1 2 -2ZM3 10h18M3 15h18M9 4v16', // 3 uses, 3 artboards, 20/22
  grip: 'M7.8 6a1.2 1.2 0 1 0 2.4 0a1.2 1.2 0 1 0 -2.4 0M13.8 6a1.2 1.2 0 1 0 2.4 0a1.2 1.2 0 1 0 -2.4 0M7.8 12a1.2 1.2 0 1 0 2.4 0a1.2 1.2 0 1 0 -2.4 0M13.8 12a1.2 1.2 0 1 0 2.4 0a1.2 1.2 0 1 0 -2.4 0M7.8 18a1.2 1.2 0 1 0 2.4 0a1.2 1.2 0 1 0 -2.4 0M13.8 18a1.2 1.2 0 1 0 2.4 0a1.2 1.2 0 1 0 -2.4 0', // 65 uses, 9 artboards, 14/15/16
  hand: 'M9 11V5a1.5 1.5 0 0 1 3 0v6M12 10V4a1.5 1.5 0 0 1 3 0v7M15 10V6a1.5 1.5 0 0 1 3 0v8a7 7 0 0 1-7 7h-1a6 6 0 0 1-5-3l-2.6-4.4a1.5 1.5 0 0 1 2.5-1.6L7 14V8a1.5 1.5 0 0 1 2 0', // 7 uses, 3 artboards, 11/13/16/18
  hash: 'M4 9h16M4 15h16M10 3 8 21M16 3l-2 18', // 19 uses, 10 artboards, 13/14/15/16/17/18
  help: 'M3 12a9 9 0 1 0 18 0a9 9 0 1 0 -18 0M9.5 9a2.5 2.5 0 1 1 3.5 2.3c-.6.3-1 .9-1 1.6V14M12 17.5v.01', // 1 uses, 1 artboards, 22
  image: 'M5 4h14a2 2 0 0 1 2 2v12a2 2 0 0 1 -2 2h-14a2 2 0 0 1 -2 -2v-12a2 2 0 0 1 2 -2ZM7 10a2 2 0 1 0 4 0a2 2 0 1 0 -4 0M21 17l-5-5-9 8', // 3 uses, 3 artboards, 16
  import: 'M12 4v12M7 11l5 5 5-5M4 20h16', // 3 uses, 3 artboards, 16
  info: 'M3 12a9 9 0 1 0 18 0a9 9 0 1 0 -18 0M12 11v5M12 8v.01', // 6 uses, 6 artboards, 13/15/16/18/20
  keyboard: 'M4 6h16a2 2 0 0 1 2 2v8a2 2 0 0 1 -2 2h-16a2 2 0 0 1 -2 -2v-8a2 2 0 0 1 2 -2ZM6 10h.01M10 10h.01M14 10h.01M18 10h.01M7 14h10', // 2 uses, 1 artboards, 13
  link: 'M10 14a5 5 0 0 0 7 0l3-3a5 5 0 0 0-7-7l-1 1M14 10a5 5 0 0 0-7 0l-3 3a5 5 0 0 0 7 7l1-1', // 28 uses, 13 artboards, 13/15/16/17/18/19/20
  list: 'M9 6h11M9 12h11M9 18h11M4 6h.01M4 12h.01M4 18h.01', // 6 uses, 6 artboards, 15/16/20
  live: 'M10 12a2 2 0 1 0 4 0a2 2 0 1 0 -4 0M16.2 7.8a6 6 0 0 1 0 8.4M7.8 16.2a6 6 0 0 1 0-8.4M19 5a10 10 0 0 1 0 14M5 19A10 10 0 0 1 5 5', // 4 uses, 2 artboards, 12/16/20
  lock: 'M6 11h12a2 2 0 0 1 2 2v6a2 2 0 0 1 -2 2h-12a2 2 0 0 1 -2 -2v-6a2 2 0 0 1 2 -2ZM8 11V7a4 4 0 0 1 8 0v4', // 26 uses, 14 artboards, 11/12/13/14/15/16/17/18/19/20
  mapPin: 'M12 21s-7-6.2-7-12a7 7 0 0 1 14 0c0 5.8-7 12-7 12ZM9.5 9a2.5 2.5 0 1 0 5 0a2.5 2.5 0 1 0 -5 0', // 3 uses, 3 artboards, 15/16
  megaphone: 'M3 11v2a1 1 0 0 0 1 1h3l6 4V6L7 10H4a1 1 0 0 0-1 1ZM17 9a4 4 0 0 1 0 6', // 1 uses, 1 artboards, 22
  message: 'M21 12a8 8 0 0 1-11.6 7.1L4 20l1-4.6A8 8 0 1 1 21 12Z', // 3 uses, 3 artboards, 16/20/22
  minus: 'M5 12h14', // 37 uses, 6 artboards, 13/15
  monitor: 'M5 4h14a2 2 0 0 1 2 2v8a2 2 0 0 1 -2 2h-14a2 2 0 0 1 -2 -2v-8a2 2 0 0 1 2 -2ZM8 20h8M12 16v4', // 4 uses, 3 artboards, 16/17/18
  more: 'M3.6 12a1.4 1.4 0 1 0 2.8 0a1.4 1.4 0 1 0 -2.8 0M10.6 12a1.4 1.4 0 1 0 2.8 0a1.4 1.4 0 1 0 -2.8 0M17.6 12a1.4 1.4 0 1 0 2.8 0a1.4 1.4 0 1 0 -2.8 0', // 69 uses, 19 artboards, 16/17/18/19/20
  paperclip: 'M21 11l-8.5 8.5a5 5 0 0 1-7-7L14 4a3.5 3.5 0 0 1 5 5l-8.5 8.5a2 2 0 0 1-3-3L15 7', // 3 uses, 3 artboards, 20
  pencil: 'M12 20h9M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4Z', // 40 uses, 26 artboards, 13/14/15/16/17/18/19
  pin: 'M12 17v5M9 3h6l-1 6 3 3v2H7v-2l3-3Z', // 8 uses, 3 artboards, 16/18
  play: { fill: 'M7 4.5v15a1 1 0 0 0 1.5.9l12-7.5a1 1 0 0 0 0-1.8l-12-7.5A1 1 0 0 0 7 4.5Z' }, // 21 uses, 7 artboards, 11/13/14/16
  plus: 'M12 5v14M5 12h14', // 86 uses, 37 artboards, 13/14/15/16/17/18/20/22
  qr: 'M4 3h5a1 1 0 0 1 1 1v5a1 1 0 0 1 -1 1h-5a1 1 0 0 1 -1 -1v-5a1 1 0 0 1 1 -1ZM15 3h5a1 1 0 0 1 1 1v5a1 1 0 0 1 -1 1h-5a1 1 0 0 1 -1 -1v-5a1 1 0 0 1 1 -1ZM4 14h5a1 1 0 0 1 1 1v5a1 1 0 0 1 -1 1h-5a1 1 0 0 1 -1 -1v-5a1 1 0 0 1 1 -1ZM14 14h3v3h-3zM20 14v.01M14 20h.01M17 20h4v-3', // 7 uses, 2 artboards, 13/22
  refresh: 'M3 12a9 9 0 0 1 15.5-6.2L21 8M21 3v5h-5M21 12a9 9 0 0 1-15.5 6.2L3 16M3 21v-5h5', // 2 uses, 2 artboards, 13/15
  repeat: 'M17 2l4 4-4 4M3 11V9a3 3 0 0 1 3-3h15M7 22l-4-4 4-4M21 13v2a3 3 0 0 1-3 3H3', // 7 uses, 4 artboards, 11/14/15
  reply: 'M9 14 4 9l5-5M4 9h10a6 6 0 0 1 6 6v5', // 2 uses, 2 artboards, 16/18
  rotateCcw: 'M3 12a9 9 0 1 0 3-6.7L3 8M3 3v5h5', // 14 uses, 4 artboards, 13/15
  scheduled: 'M5 5h14a2 2 0 0 1 2 2v12a2 2 0 0 1 -2 2h-14a2 2 0 0 1 -2 -2v-12a2 2 0 0 1 2 -2ZM3 10h18M8 3v4M16 3v4M12 14v3l2 1', // 4 uses, 2 artboards, 12/13/14
  search: 'M4 11a7 7 0 1 0 14 0a7 7 0 1 0 -14 0M20 20l-3.5-3.5', // 28 uses, 25 artboards, 15/16/17/18/19/20
  send: 'M22 2 11 13M22 2l-7 20-4-9-9-4Z', // 12 uses, 10 artboards, 16/18/19
  settings: 'M4 6h10M18 6h2M4 12h4M12 12h8M4 18h12M14 6a2 2 0 1 0 4 0a2 2 0 1 0 -4 0M8 12a2 2 0 1 0 4 0a2 2 0 1 0 -4 0M16 18a2 2 0 1 0 4 0a2 2 0 1 0 -4 0', // 5 uses, 5 artboards, 15/20
  share: 'M4 12v7a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-7M16 6l-4-4-4 4M12 2v13', // 1 uses, 1 artboards, 16
  smile: 'M3 12a9 9 0 1 0 18 0a9 9 0 1 0 -18 0M8 14s1.5 2 4 2 4-2 4-2M9 9h.01M15 9h.01', // 4 uses, 3 artboards, 16/18
  sparkles: 'M12 3l1.8 4.6L18.5 9.5l-4.7 1.8L12 16l-1.8-4.7L5.5 9.5l4.7-1.9ZM19 15l.8 2 2 .8-2 .8-.8 2-.8-2-2-.8 2-.8Z', // 14 uses, 5 artboards, 13/15/16/18/20/22
  star: 'M12 3l2.7 5.6 6.1.9-4.4 4.3 1 6.1L12 17l-5.4 2.9 1-6.1-4.4-4.3 6.1-.9Z', // 9 uses, 7 artboards, 15/16/17/19/20
  stats: 'M5 20V10M12 20V4M19 20v-7', // 6 uses, 3 artboards, 15/20
  stop: 'M8 6h8a2 2 0 0 1 2 2v8a2 2 0 0 1 -2 2h-8a2 2 0 0 1 -2 -2v-8a2 2 0 0 1 2 -2Z', // 5 uses, 5 artboards, 15/20
  sun: 'M8 12a4 4 0 1 0 8 0a4 4 0 1 0 -8 0M12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4', // 1 uses, 1 artboards, 18
  swap: 'M7 4 3 8l4 4M3 8h14M17 20l4-4-4-4M21 16H7', // 5 uses, 3 artboards, 15/16/19
  target: { d: 'M3 12a9 9 0 1 0 18 0a9 9 0 1 0 -18 0', fill: 'M8 12a4 4 0 1 0 8 0a4 4 0 1 0 -8 0' }, // 27 uses, 12 artboards, 11/13/14/15/17/18
  terminal: 'M5 4h14a2 2 0 0 1 2 2v12a2 2 0 0 1 -2 2h-14a2 2 0 0 1 -2 -2v-12a2 2 0 0 1 2 -2ZM7 9l3 3-3 3M13 15h4', // 15 uses, 4 artboards, 11/14/20
  textShort: 'M4 7h16M4 12h10M4 17h6', // 13 uses, 9 artboards, 13/14/15/16/17/18
  thumbsUp: 'M7 10v11M15 5.9 14 10h5.8a2 2 0 0 1 2 2.3l-1.4 7a2 2 0 0 1-2 1.7H7V10l4-8a3 3 0 0 1 4 3.9Z', // 2 uses, 2 artboards, 13
  trash: 'M4 7h16M10 11v6M14 11v6M6 7l1 13h10l1-13M9 7V4h6v3', // 52 uses, 16 artboards, 15/16/17/18/19
  unlock: 'M6 11h12a2 2 0 0 1 2 2v6a2 2 0 0 1 -2 2h-12a2 2 0 0 1 -2 -2v-6a2 2 0 0 1 2 -2ZM8 11V7a4 4 0 0 1 7.5-2', // 3 uses, 1 artboards, 11/14
  upload: 'M12 16V4M7 9l5-5 5 5M4 16v3a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-3', // 13 uses, 7 artboards, 12/16/20
  users: 'M5 8a4 4 0 1 0 8 0a4 4 0 1 0 -8 0M2 21a7 7 0 0 1 14 0M17 4a4 4 0 0 1 0 8M22 21a7 7 0 0 0-4-6.3', // 28 uses, 21 artboards, 14/15/16/17/18/19/20/22/30
  video: 'M5 5h10a2 2 0 0 1 2 2v10a2 2 0 0 1 -2 2h-10a2 2 0 0 1 -2 -2v-10a2 2 0 0 1 2 -2ZM17 10l4-2v8l-4-2', // 10 uses, 3 artboards, 13/16/17/19/20
  volumeOff: 'M11 5 6 9H3v6h3l5 4V5ZM22 9l-6 6M16 9l6 6', // 11 uses, 6 artboards, 12/15/16/19
  // Not drawn in the artboards; kept for the screens that use them.
  arrowBack: 'M19 12H5M11 18l-6-6 6-6',
  menu: 'M4 6h16M4 12h16M4 18h16',
  moon: 'M21 12.8A9 9 0 1 1 11.2 3 7 7 0 0 0 21 12.8Z',
  sidebar: 'M3 5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2ZM9 3v18',
  logout: 'M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4M16 17l5-5-5-5M21 12H9',
  inbox: 'M22 12h-6l-2 3h-4l-2-3H2M5.5 5h13L22 12v6a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2v-6Z',
  home: 'M3 10.5 12 3l9 7.5V21h-6v-6H9v6H3Z',
  me: 'M20 21a8 8 0 1 0-16 0M12 13a4 4 0 1 0 0-8 4 4 0 0 0 0 8Z',
  scan: 'M3 7V5a2 2 0 0 1 2-2h2M17 3h2a2 2 0 0 1 2 2v2M21 17v2a2 2 0 0 1-2 2h-2M7 21H5a2 2 0 0 1-2-2v-2M7 12h10',
  rubric: 'M3 5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2ZM3 9h18M3 15h18M9 3v18',
  userPlus: 'M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2M9 11a4 4 0 1 0 0-8 4 4 0 0 0 0 8M19 8v6M22 11h-6',
  award: 'M12 15a6 6 0 1 0 0-12 6 6 0 0 0 0 12ZM8.2 13.9 7 22l5-3 5 3-1.2-8.1',
} satisfies Record<string, string | { d?: string; fill: string }>

export type IconName = keyof typeof ICONS

/** Every icon name, for the gallery and the tests. */
export const ICON_NAMES = Object.keys(ICONS) as IconName[]
