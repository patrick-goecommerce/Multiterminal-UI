# MCP-Server bei Bedarf

Issue: #229 · Paket: `internal/mcplazy`

## Ziel

Ein neues Claude-Pane startet keinen lokalen MCP-Server. Ruft Claude ein Werkzeug auf, startet genau
dieser eine Server für genau dieses Pane, und nach 10 Minuten ohne Aufruf endet er wieder. Profile
(#179) bleiben als Filter bestehen.

## Weg

MTUI hängt an die Kommandozeile `--mcp-config <Datei>`. Darin behält jeder stdio-Server seinen Namen,
zeigt aber auf `http://127.0.0.1:<port>/mcp/<name>`. Dadurch bleiben Werkzeugnamen, Berechtigungen
und Skills gültig. Der Endpunkt beantwortet Verbindungsaufbau und Listen aus einem Zwischenspeicher
(`~/.multiterminal/mcp-lazy/tools`) und startet den echten Server erst bei `tools/call`,
`prompts/get`, `resources/read` und Ähnlichem.

Zuständig ist, wem die Sessions gehören: `mtuid` im Daemon-Modus, sonst das Fenster. Es gibt eine
Stelle für alle Starts, `hub.Embedded.prepareMCP`. Chats laufen außerhalb des Hosts und nutzen
immer den Endpunkt des Fensters.

## Gemessen mit Claude Code 2.1.358 (Windows)

| Frage | Ergebnis |
|---|---|
| Ersetzt die eigene Konfiguration die globale? | Ja, je Name, auch **ohne** `--strict-mcp-config`: Nutzer-, lokale, `.mcp.json`- und Plugin-Server (`plugin:<plugin>:<server>`) starten nicht mehr. Entfernte Server und claude.ai-Konnektoren bleiben, wie sie sind. |
| Arbeitet Claude mit gespeicherten Werkzeuglisten? | Ja, samt Werkzeugsuche und Aufruf. |
| Übersteht der erste Aufruf einen Kaltstart? | Als einfache JSON-Antwort nur bis 60 s, danach „The operation timed out“. Als Ereignisstrom ja (70 s gemessen). |
| Und ein langer, stiller Aufruf? | Bricht bei HTTP nach 300 s ab, bei stdio laut Doku erst nach 30 min. Mit eigenem `timeout` am Eintrag laufen 330 s durch. |

Daraus folgt: kein `--strict` ohne Profil, Antworten auf Aufrufe immer als Strom, `timeout` immer
gesetzt. Einen stillen Aufruf beendet MTUI nach 30 Minuten selbst, wie es bei stdio wäre.

## Was bei Claude Code bleibt

Im Zweifel startet Claude den Server selbst, wie bisher:

- Server aus `.mcp.json`, die der Nutzer nicht freigegeben hat oder deren Ordner nicht vertraut ist.
  Das Vertrauen geht vor: Auch eine Freigabe in den Nutzereinstellungen (`enabledMcpjsonServers`,
  `enableAllProjectMcpServers`) zählt erst in einem vertrauten Ordner. Sonst liefe der Befehl eines geklonten Repos ohne die Rückfrage, die Claude dafür stellt. Nach der
  Freigabe startet der Server in diesem Pane noch direkt, ab dem nächsten bei Bedarf.
- Alles, wenn Regeln gelten, die Server am Befehl erkennen (`allowedMcpServers`,
  `deniedMcpServers`) oder verwaltete Einstellungen vorliegen.
- Plugin-Server mit `${user_config.*}`, weil deren Werte in Claudes Geheimnisspeicher liegen.
- Server, die der Nutzer auf „immer sofort“ stellt (`mcp_start.eager_servers`), und alle bei
  `mcp_start.always_eager`.

## Sicherheit

- Nur `127.0.0.1`, Port vom Betriebssystem, eigener Zufallsschlüssel je Pane. Er führt nur zu den
  Servern dieses Panes.
- `Host` muss genau stimmen, eine Anfrage mit `Origin` wird abgelehnt (Browser, DNS-Rebinding).
- Der Schlüssel steht in einer Datei, nicht in der Kommandozeile. Die Datei geht mit dem Pane, nach
  einem Absturz räumt der nächste Start sie weg.
- Fehlertexte eines Servers gehen bereinigt an Claude (Argumente und Umgebungswerte ersetzt) und gar
  nicht ins Log.

## Lebensdauer

- Ein Pane endet, schläft ein oder wird geschlossen: Seine Server enden mit, der Aufruf kehrt erst
  zurück, wenn die Prozesse weg sind.
- MTUI oder `mtuid` stürzt ab: Unter Windows beendet das Job-Objekt jedes Servers den Prozessbaum.
- Die Werkzeugliste wird gelesen beim ersten Mal, bei geänderter Konfiguration, nach 7 Tagen und bei
  jedem echten Start. Weicht sie ab, bekommt Claude `list_changed`.
- Ein Server, der dabei nicht antwortet, wird 15 Minuten in Ruhe gelassen.

## Bekannte Grenzen

- Ein Server verliert nach 10 Minuten Leerlauf, was er nur im Speicher hält (etwa eine offene
  Browser-Sitzung). Dafür ist „immer sofort“ da. Abonnierte Ressourcen halten einen Server wach.
- Hintergrundaufgaben (`tasks`) werden nicht angeboten, sie überlebten den Leerlauf nicht.
- Unter Linux und macOS gibt es kein Job-Objekt: Nach einem Absturz endet ein Server erst, wenn er
  merkt, dass seine Eingabe geschlossen ist.
