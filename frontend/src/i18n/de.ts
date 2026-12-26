const de = {
  // App-level
  app: {
    agentDone: 'Agent fertig – #{number}',
    terminalError: 'Terminal-Fehler (Session {id}): {msg}',
    bindWarning: 'Ein lokaler Dienst konnte nicht gestartet werden und steht in dieser MTUI-Instanz nicht zur Verfügung:\n\n{details}\n\nMeist ist der Port bereits belegt oder von der Firewall blockiert.',
    bindService: {
      focus: 'Fenster-Fokus per Benachrichtigungsklick',
      mcp: 'Agent-Steuerung (MCP-Server)',
    },
    mergeConflicts: 'Merge-Konflikte erkannt{op}',
    conflictFiles: '{count} Datei(en) mit Konflikten',
    maxPanes: 'Max. {max} Terminals pro Tab erreicht.',
    notifyDone: '{name} - Fertig',
    notifyDoneBody: 'Claude ist fertig. Prompt bereit.',
    notifyInput: '{name} - Eingabe nötig',
    notifyInputBody: 'Claude wartet auf Bestätigung.',
    worktreePathBlocked: 'Schreibversuch blockiert',
    worktreePathBlockedBody: 'Claude wollte außerhalb des aktiven Worktrees schreiben ({path}) — blockiert.',
  },

  // TabBar
  tabBar: {
    rename: 'Tab umbenennen:',
    newTab: 'Neuer Tab (Ctrl+T)',
    editSkills: 'Projekt-Skills bearbeiten',
    detachWindow: 'In neuem Fenster öffnen',
    closeTab: 'Tab schließen',
  },

  // CloseTabConfirmDialog
  closeTabConfirm: {
    title: 'Tab schließen?',
    body: '„{name}“ hat noch {count} aktive Pane(s). Beim Schließen werden alle laufenden Sitzungen beendet.',
    cancel: 'Abbrechen',
    confirm: 'Tab schließen',
  },

  // Toolbar
  toolbar: {
    noDir: '(kein Verzeichnis)',
    changeDirEnabled: 'Arbeitsverzeichnis ändern: {dir}',
    changeDirDisabled: 'Alle Terminals schließen um Verzeichnis zu ändern ({dir})',
    paneCount: '{count} / {max} Terminals',
    maxReached: 'Max. {max} Terminals erreicht',
    newTerminal: 'Neues Terminal (Ctrl+N)',
    commandPalette: 'Befehlspalette',
    files: 'Dateien (Ctrl+B)',
    audioOn: 'Audio einschalten',
    audioOff: 'Audio stumm schalten',
    settings: 'Einstellungen',
  },

  // Sidebar
  sidebar: {
    unpin: 'Sidebar lösen',
    pin: 'Sidebar anpinnen',
    search: 'Suchen...',
    noResults: 'Keine Ergebnisse',
  },

  // Footer
  footer: {
    commitJustNow: 'Letzter Commit: gerade eben',
    commitMinutes: 'Letzter Commit: {min}m',
    commitHours: 'Letzter Commit: {h}h {m}m',
    conflicts: '\u26A0 {count} Konflikt(e){op}',
    updateAvailable: 'Update v{version} verfügbar',
    updateApply: 'Update v{version} installieren',
    updating: 'Aktualisiere…',
    restarting: 'Neustart läuft…',
    updateFailed: 'Update fehlgeschlagen',
    editSkills: 'Projekt-Skills bearbeiten',
    openIssues: 'GitHub Issues öffnen',
    openPulls: 'GitHub Pull Requests öffnen',
  },

  // LaunchDialog
  launch: {
    titleIssue: 'Agent für #{number}',
    titleNew: 'Neues Terminal',
    claudeNotFound: 'Claude CLI nicht gefunden.',
    settingsLink: 'Einstellungen',
    codexNotFound: 'Codex CLI nicht gefunden.',
    codexInstall: 'npm i -g @openai/codex',
    geminiNotFound: 'Gemini CLI nicht gefunden.',
    geminiInstall: 'npm i -g @google/gemini-cli',
    shell: 'Shell',
    shellDesc: 'Standard-Terminal',
    claude: 'Claude Code',
    claudeDesc: 'Normal-Modus',
    claudeYolo: 'Claude YOLO',
    claudeYoloDesc: 'Alle Berechtigungen',
    claudeAuto: 'Claude Auto',
    claudeAutoDesc: 'Auto-Genehmigung',
    codex: 'Codex',
    codexDesc: 'OpenAI Codex CLI',
    codexAuto: 'Codex Auto',
    codexAutoDesc: 'Full-Auto Modus',
    gemini: 'Gemini',
    geminiDesc: 'Google Gemini CLI',
    geminiYolo: 'Gemini Sandbox',
    geminiYoloDesc: 'Sandbox-Modus',
    modelLabel: 'Claude Modell:',
    mcpLabel: 'MCP-Profil:',
    mcpGlobal: 'Alle (global registriert)',
    mcpNone: 'Kein MCP',
    mcpHint: 'Begrenzt, welche MCP-Server dieser Pane nutzen kann. Lokale Server starten erst beim ersten Aufruf.',
    cancel: 'Abbrechen (Esc)',
  },

  // SettingsDialog
  settings: {
    title: 'Einstellungen',
    theme: 'Theme',
    themeDesc: 'Farbschema der gesamten Oberfläche.',
    terminalColor: 'Terminal-Farbe',
    terminalColorDesc: 'Bestimmt Akzentfarbe, Cursor und fokussierte Rahmen.',
    fontFamily: 'Schriftart',
    fontFamilyDesc: 'Monospace-Schriftart für alle Terminals.',
    fontDefault: 'Standard (Cascadia Code, Fira Code, ...)',
    fontNotInstalled: '(nicht installiert)',
    fontSize: 'Schriftgröße',
    fontSizeDesc: 'Basis-Schriftgröße in Pixel. Ctrl+Scroll zum Zoomen pro Pane.',
    logging: 'Logging',
    loggingDesc: 'Schreibt detaillierte Protokolle in eine Datei. Wird automatisch deaktiviert nach 3 stabilen Starts.',
    active: 'Aktiv',
    inactive: 'Inaktiv',
    openLogDir: 'Log-Ordner öffnen',
    worktrees: 'Git Worktrees',
    worktreesDesc: 'Erstellt pro Issue ein isoliertes Arbeitsverzeichnis statt nur einen Branch zu wechseln.',
    cliTools: 'CLI-Tools',
    cliToolsDesc: 'Aktivierte Tools erscheinen in der Terminal-Auswahl (Ctrl+N).',
    claudePathDesc: 'Pfad zur Claude Code CLI. Leer lassen für automatische Erkennung.',
    claudePlaceholder: 'claude (automatisch)',
    browse: 'Durchsuchen',
    detect: 'Erkennen',
    found: 'Gefunden: {path}',
    notFound: 'Nicht gefunden',
    codexPathDesc: 'Pfad zur Codex CLI. Installation: npm i -g @openai/codex',
    codexPlaceholder: 'codex (automatisch)',
    codexNotFound: 'Nicht gefunden — npm i -g @openai/codex',
    geminiPathDesc: 'Pfad zur Gemini CLI. Installation: npm i -g @google/gemini-cli',
    geminiPlaceholder: 'gemini (automatisch)',
    geminiNotFound: 'Nicht gefunden — npm i -g @google/gemini-cli',
    audio: 'Audio',
    audioDesc: 'Akustische Benachrichtigungen wenn ein Agent fertig ist oder Eingabe braucht.',
    audioWhenFocused: 'Auch bei fokussiertem Fenster',
    volume: 'Lautstärke',
    doneSound: 'Fertig-Sound',
    doneSoundDefault: 'Standard (Synthesizer)',
    inputSound: 'Eingabe-Sound',
    errorSound: 'Fehler-Sound',
    preview: 'Vorschau',
    keepAlive: 'Session Keep-Alive',
    keepAliveDesc: 'Öffnet beim Start ein Claude-Pane, falls keines läuft, und schickt nach dem Start und nach jeder längeren Ruhe eine Nachricht an Claude. Jede Nachricht verbraucht Kontingent. Ab Werk aus.',
    keepAliveInterval: 'Intervall (Minuten)',
    keepAliveMessage: 'Nachricht',
    statusLine: 'Claude Statusline',
    statusLineDesc: 'Aktiviert eine Statuszeile in Claude Code Panes (Modell, Kontext-%, Kosten). Schreibt in ~/.claude/settings.json.',
    statusLineConflict: 'Achtung: Eine externe statusLine-Konfiguration wurde erkannt und wird beim Speichern überschrieben.',
    statusLineExtended: 'Erweitert — 2-zeilig mit Verzeichnis',
    statusLineModel: 'Modell-Name',
    statusLineContext: 'Kontext-Auslastung %',
    statusLineCost: 'Kosten ($)',
    statusLineDuration: 'Dauer',
    backgroundAgents: 'Hintergrund-Agenten',
    bgDesc: 'Optionale Agenten die bei jedem Commit automatisch im Hintergrund laufen.',
    bgReviewEnabled: 'Automatisches Review bei Commit',
    bgReviewTool: 'Review-Tool',
    bgReviewModel: 'Review-Modell',
    bgReviewPrompt: 'Review-Prompt',
    bgReviewPromptHint: '{diff} wird durch den Commit-Diff ersetzt',
    bgReviewPromptDefault: 'Standard',
    bgTestEnabled: 'Automatische Tests bei Commit',
    bgTestCommand: 'Test-Befehl',
    bgTestPlaceholder: 'z.B. go test ./...',
    reset: 'Standard',
    cancel: 'Abbrechen',
    save: 'Speichern',
  },

  // CommandPalette
  commandPalette: {
    title: 'Befehlspalette',
    placeholder: 'Befehl / Text',
    namePlaceholder: 'Name (z.B. Run Tests)',
    save: 'Speichern',
    cancel: 'Abbrechen',
    edit: 'Bearbeiten',
    delete: 'Löschen',
    addNew: '+ Neuen Befehl anlegen',
    add: 'Hinzufügen',
  },

  // ProjectDialog
  project: {
    title: 'Projekt hinzufügen',
    subtitle: 'Wähle wie du ein Projekt öffnen möchtest',
    openFolder: 'Vorhandenen Ordner öffnen',
    openFolderDesc: 'Ein bestehendes Projekt auf diesem Computer öffnen',
    createNew: 'Neues Projekt erstellen',
    createNewDesc: 'Einen neuen Projektordner anlegen',
    namePrompt: 'Projektname:',
  },

  // TerminalPane
  terminal: {
    rebuildWaiting: 'Verlauf wird geladen …',
    rebuildFailed: 'Die Sitzung antwortet nicht',
    rebuildFailedNote: 'Der Verlauf fehlt noch, Eingaben kommen deshalb nicht an. MTUI versucht es weiter.',
    rebuildRetry: 'Erneut versuchen',
    restartConfirm: 'Den Prozess dieses Panes beenden und neu starten? Ein Claude-Gespräch wird fortgesetzt, laufende Arbeit bricht ab.',
    restartFailed: 'Der Neustart ist fehlgeschlagen. Das Pane bleibt stehen.',
    processExited: 'Prozess beendet',
    restart: 'Neu starten',
    close: 'Schließen',
    devServer: 'Dev Server',
    urlOpened: '{url} geöffnet',
    urlDetected: '{url} erkannt',
  },

  // PaneTitlebar
  titlebar: {
    doubleClickRename: 'Doppelklick zum Umbenennen',
    issueActions: 'Issue-Aktionen',
    commitPush: 'Commit & Push',
    createPR: 'PR erstellen',
    closeIssue: 'Issue schließen',
    pipelineQueue: 'Pipeline Queue',
    maximize: 'Maximize',
    closePane: 'Close',
  },

  // TerminalSearch
  search: {
    placeholder: 'Suchen... (Enter=weiter, Shift+Enter=zurück)',
    previous: 'Vorheriger (Shift+Enter)',
    next: 'Nächster (Enter)',
    close: 'Schließen (Esc)',
  },

  // CrashDialog
  crash: {
    title: 'Instabilität erkannt',
    description: 'Die letzten zwei Sitzungen wurden nicht sauber beendet. Möchtest du das Logging aktivieren, um die Ursache zu finden?',
    hint: 'Das Log wird automatisch deaktiviert, sobald 3 Sitzungen wieder stabil laufen.',
    dismiss: 'Nein, danke',
    enable: 'Logging aktivieren',
  },

  // BranchConflictDialog
  branchConflict: {
    title: 'Branch-Konflikt',
    current: 'Aktuell:',
    target: 'Ziel:',
    dirtyWarning: 'Uncommitted Changes vorhanden — Branch-Wechsel nicht möglich.',
    switchBranch: 'Branch wechseln',
    switchDesc: 'Zum Issue-Branch wechseln{dirty}',
    stay: 'Im Branch bleiben',
    stayDesc: 'Session ohne Branch-Wechsel starten',
    createWorktree: 'Worktree erstellen',
    worktreeDesc: 'Isoliertes Verzeichnis für Issue #{number}',
    cancel: 'Abbrechen (Esc)',
  },

  // IssueDialog
  issue: {
    editTitle: 'Issue #{number} bearbeiten',
    createTitle: 'Neues Issue',
    titleRequired: 'Titel ist erforderlich',
    saveError: 'Fehler beim Speichern',
    titleLabel: 'Titel',
    descLabel: 'Beschreibung',
    descPlaceholder: 'Beschreibung (Markdown)...',
    labelsLabel: 'Labels',
    statusLabel: 'Status',
    saveHint: 'Ctrl+Enter zum Speichern',
    cancel: 'Abbrechen',
    saving: 'Speichere...',
    save: 'Speichern',
    create: 'Erstellen',
  },

  // IssuesView
  issues: {
    ghNotFound: 'GitHub CLI nicht gefunden',
    ghInstall: 'Bitte gh installieren:',
    notAuthenticated: 'Nicht angemeldet',
    loginPrompt: 'Bitte anmelden:',
    filterOpen: 'Open',
    filterClosed: 'Closed',
    filterAll: 'Alle',
    refresh: 'Aktualisieren',
    createIssue: 'Neues Issue',
    filterPlaceholder: 'Issues filtern...',
    loading: 'Laden...',
    noIssues: 'Keine Issues',
    agentActivity: 'Agent: {activity}',
    openInBrowser: 'Im Browser öffnen',
    launchForIssue: 'Claude für dieses Issue starten',
  },

  // ContextMenu
  contextMenu: {
    copy: 'Kopieren',
    paste: 'Einfügen',
    selectAll: 'Alles auswählen',
    search: 'Suchen',
    clearTerminal: 'Terminal leeren',
    newTerminal: 'Neues Terminal',
    sleepPane: 'Pane einschlafen',
  },

  // QueuePanel
  queue: {
    title: 'Pipeline Queue',
    clearDone: 'Clear done ({count})',
    placeholder: 'Prompt eingeben... (Enter = Add)',
    empty: 'Queue ist leer. Prompts werden nacheinander abgearbeitet.',
    remove: 'Entfernen',
    pending: '{count} wartend',
  },

  // SourceControlView
  sourceControl: {
    conflicts: 'Konflikte',
    modified: 'Modified',
    added: 'Added',
    untracked: 'Untracked',
    deleted: 'Deleted',
    renamed: 'Renamed',
    mergeInProgress: '{op} in Bearbeitung',
    noChanges: 'Keine Änderungen',
    copied: 'kopiert!',
    addedBadge: 'hinzugefügt!',
    copyPath: 'Pfad kopieren',
    addToGitignore: 'Zu .gitignore hinzufügen',
  },

  // FileTreeItem
  fileTree: {
    copyPath: 'Pfad kopieren',
    removeFavorite: 'Favorit entfernen',
    addFavorite: 'Als Favorit markieren',
    copied: 'kopiert!',
  },

  // FavoritesSection
  favorites: {
    noFavorites: 'Keine Favoriten',
    removeFavorite: 'Favorit entfernen',
  },

  // PaneGrid
  paneGrid: {
    empty: 'Kein Terminal offen.',
    emptyHint: 'Drücke Ctrl+N oder klicke + New Terminal (max. {max} pro Tab)',
  },

  // Tab-level error boundary (App.svelte)
  tabError: {
    title: 'Dieser Tab konnte nicht dargestellt werden.',
    hint: 'Die übrigen Tabs laufen weiter. Deine Sessions sind nicht betroffen.',
    reset: 'Erneut versuchen',
  },

  // PaneErrorBoundary
  paneError: {
    title: 'Pane-Fehler',
    restart: 'Neu starten',
    close: 'Schließen',
  },

  // FilePreview
  filePreview: {
    loading: 'Laden...',
    binaryFile: 'Binärdatei kann nicht angezeigt werden',
    file: 'Datei',
    openInEditor: 'Im Editor öffnen',
    edit: 'Bearbeiten',
    close: 'Schließen',
    openInBrowser: 'Im Browser öffnen',
  },

  // IssueDetail
  issueDetail: {
    toggleState: 'Status ändern',
    edit: 'Bearbeiten',
    comments: 'Kommentare ({count})',
    commentPlaceholder: 'Kommentar schreiben...',
    sending: 'Sende...',
    send: 'Senden',
  },

  // SetupDialog
  setup: {
    title: 'Willkommen bei Multiterminal',
    subtitle: 'Richte dein Setup ein',
    languageLabel: 'Sprache',
    cliToolsLabel: 'CLI-Tools aktivieren',
    cliToolsDesc: 'Wähle welche AI-Tools du verwenden möchtest.',
    finishButton: 'Los geht\'s',
    skipButton: 'Überspringen',
  },

  // Dashboard
  dashboard: {
    sessions: '{count} Session | {count} Sessions',
    tabs: '{count} Tab | {count} Tabs',
    laneStarting: 'STARTET',
    laneAttention: 'ACHTUNG',
    laneInProgress: 'IN ARBEIT',
    laneDone: 'FERTIG',
    laneIdle: 'LEERLAUF',
    statusStarting: 'startet...',
    statusAttention: 'Achtung',
    statusError: 'Fehler',
    statusWorking: 'arbeitet',
    statusDone: 'fertig',
    statusIdle: 'Leerlauf',
  },

  // Footer
  footerShortcuts: {
    new: 'Ctrl+N:Neu',
    pane: 'Ctrl+1-9:Pane',
    search: 'Ctrl+F:Suche',
    zoom: 'Ctrl+Z:Zoom',
    files: 'Ctrl+B:Dateien',
    issues: 'Ctrl+I:Issues',
    skills: 'Ctrl+⇧+S:Skills',
  },

  // Common
  common: {
    cancel: 'Abbrechen',
    save: 'Speichern',
    close: 'Schließen',
    loading: 'Laden...',
  },
} as const;

export default de;
