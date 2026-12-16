# staxdocs (Deutsch)

Dies ist eine Kurzfassung. Die vollständige und maßgebliche Beschreibung steht in der
[englischen README](README.md).

staxdocs ist ein **inoffizielles** Kommandozeilenwerkzeug, das die STACKIT-Produktdokumentation
auf [docs.stackit.cloud](https://docs.stackit.cloud) durchsucht und liest, auf Englisch und auf
Deutsch. Der Autor ist nicht mit STACKIT verbunden. STACKIT unterstützt dieses Werkzeug nicht.

## Was es tut

staxdocs ist für einen KI-Agenten und die Person, die mit ihm arbeitet. Der Agent findet den
Abschnitt der Dokumentation, der eine Frage beantwortet, liest diesen Abschnitt und zitiert
ihn: die URL des Abschnitts mit ihrem `#anker`, das Datum der letzten Änderung der Seite und
das Datum, an dem staxdocs die Seite abgerufen hat. Die Person öffnet den Link und prüft die
Antwort an der Seite, oder sie sieht sich dort ein Diagramm an.

- `find` ordnet Abschnitte aus allen Seiten nach Relevanz.
- `get` zeigt die Gliederung einer Seite.
- `section` gibt einen Abschnitt als Markdown aus.
- `index` baut den lokalen Index auf oder aktualisiert ihn.
- `--json` gibt JSON mit einer festen Struktur aus, damit ein Agent das Ergebnis lesen kann.
- `staxdocs mcp` stellt `find`, `get` und `section` als MCP-Server über stdio bereit. Er
  funktioniert mit jedem MCP-Client und jedem Modell, das Tool-Aufrufe unterstützt.

Jede Person crawlt die Dokumentation auf ihrem eigenen Rechner. staxdocs verteilt keine
Inhalte der Dokumentation und betreibt keinen Server.

## Installation

Mit Homebrew, auf macOS oder Linux:

```
brew install kevin-burns/tap/staxdocs
```

Mit Go 1.27 oder neuer:

```
go install github.com/kevin-burns/staxdocs@latest
```

Unter Windows: `go install` oder das Archiv von der
[Release-Seite](https://github.com/kevin-burns/staxdocs/releases).

## Verwendung

1. Den Index für beide Sprachen aufbauen. Am 2026-12-15 dauerte das 41 s:

   ```
   staxdocs index --all
   ```

2. Mit `--lang de` auf Deutsch suchen und lesen. Ohne `--lang` gilt Englisch.

3. Für einen MCP-Client diesen Eintrag zur Liste der MCP-Server hinzufügen:

   ```json
   {"mcpServers":{"staxdocs":{"command":"staxdocs","args":["mcp"]}}}
   ```

   Die Einrichtung im Detail steht in der englischen README unter
   [Use from an MCP client](README.md#use-from-an-mcp-client).

## Beispiel: finden, lesen, zitieren

Eine Person fragt einen Agenten: „Repliziert STACKIT Block Storage meine Volumes zwischen
Verfügbarkeitszonen?“ Die Ausgaben unten sind echt, gekürzt mit `jq`.

1. Der Agent sucht den passenden Abschnitt:

   ```
   $ staxdocs find --json --lang de --limit 1 block storage replikation verfügbarkeitszonen 2>/dev/null \
       | jq '.hits[0] | {url, section}'
   {
     "url": "https://docs.stackit.cloud/de/products/storage/block-storage/basics/regions-and-availability-zones/#block-storage-regionen-und-azs",
     "section": "Block Storage Regionen und AZs"
   }
   ```

2. Der Agent liest den Abschnitt. Das Ergebnis enthält beide Daten:

   ```
   $ staxdocs section --json --lang de \
       https://docs.stackit.cloud/de/products/storage/block-storage/basics/regions-and-availability-zones/ \
       block-storage-regionen-und-azs 2>/dev/null \
       | jq '{section, last_updated, retrieved}'
   {
     "section": "Block Storage Regionen und AZs",
     "last_updated": "2026-04-02T15:06:15.000Z",
     "retrieved": "2026-12-16"
   }
   ```

   Das Markdown des Abschnitts enthält den Text der Seite und am Ende das Diagramm als Bild
   mit absoluter URL.

3. Der Agent antwortet aus diesem Text und nennt die Quelle. Die folgende Antwort ist ein
   Beispiel dafür, was ein Agent schreibt. Sie ist keine Ausgabe von staxdocs:

   > Das hängt vom Speichertyp ab. Zwischen den Single-AZ-Speichersystemen („Block Storage
   > AZ“) findet keine Replikation statt. Die Metro-Systeme („Block Storage Metro“ und „Backup
   > Storage Metro“) sind jeweils über verschiedene AZs gespannt. Die Seite zeigt diesen
   > Aufbau für Region 1 in einem Diagramm.
   >
   > Quelle: https://docs.stackit.cloud/de/products/storage/block-storage/basics/regions-and-availability-zones/#block-storage-regionen-und-azs
   > (Seite zuletzt geändert am 2026-04-02, abgerufen am 2026-12-16). Diagramm:
   > https://docs.stackit.cloud/_astro/image2021-3-4_20-26-17.D5BebKBj_2kXduG.webp

staxdocs prüft nicht, was der Agent schreibt. Es gibt dem Agenten den genauen Text und seine
Quelle, damit die Person prüfen kann.

## Grenzen auf Deutsch

Gemessen am 2026-12-15:

- Die Suche ist auf Deutsch schwächer als auf Englisch. Auf einem eigenen Testsatz von 46
  Anfragen ist hit@1 auf Englisch 0,91 und auf Deutsch 0,64. Der Testsatz ist klein.
- 178 Seiten unter `/de/` enthalten englischen Text, weil die deutsche Fassung fehlt.
- 29 deutsche URLs aus der Sitemap antworten mit 403.
- Wenn eine deutsche Suche nichts Passendes findet, kann der Agent dieselbe Frage auf Englisch
  stellen.

## Lizenz

MIT. Siehe [LICENSE](LICENSE).
