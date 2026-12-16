# staxdocs (Deutsch)

Dies ist eine Kurzfassung. Die vollständige und maßgebliche Beschreibung steht in der
[englischen README](README.md).

staxdocs ist ein **inoffizielles** Befehlszeilenprogramm (CLI), das die STACKIT-Produktdokumentation
auf [docs.stackit.cloud](https://docs.stackit.cloud) auf Englisch und Deutsch durchsucht und
liest. Der Autor steht in keiner Verbindung zu STACKIT, und STACKIT unterstützt dieses Tool
nicht.

## Was staxdocs macht

staxdocs richtet sich an einen KI-Agenten und an die Person, die mit ihm arbeitet. Der Agent
findet den Abschnitt der Dokumentation, der die Frage beantwortet, liest diesen Abschnitt und
gibt ihn als Quelle an: die URL des Abschnitts mit ihrem `#anker`, das Datum der letzten
Änderung der Seite und das Datum, an dem staxdocs die Seite abgerufen hat. Die Person öffnet
den Link und prüft die Antwort anhand der Seite oder sie sieht sich dort ein Diagramm an.

- `find` durchsucht alle Seiten und sortiert die Abschnitte nach Relevanz.
- `get` zeigt die Gliederung einer Seite.
- `section` gibt einen Abschnitt samt Unterabschnitten als Markdown aus.
- `index` baut den lokalen Index auf oder aktualisiert ihn.
- `--json` gibt JSON mit einer festen Struktur aus, damit ein Agent das Ergebnis
  direkt auswerten kann.
- `staxdocs mcp` stellt `find`, `get` und `section` als MCP-Server über stdio bereit. Er
  funktioniert mit jedem MCP-Client und jedem Modell, das Tool-Aufrufe unterstützt.

Jede staxdocs-Installation lädt die Dokumentation selbst herunter und baut daraus einen lokalen
Index. staxdocs hostet nichts und gibt keine Inhalte der Dokumentation weiter.

Ist der Index vollständig, ruft eine Suche keine Seite aus dem Netz ab. Eine Seite wird erst
dann erneut abgerufen, wenn sie gelesen wird, und höchstens einmal am Tag. Die Seitenliste aus
der Sitemap wird ebenfalls höchstens einmal am Tag neu geladen. Im Hintergrund läuft nichts.

## Installation

Mit Homebrew unter macOS oder Linux:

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

1. Den Index für beide Sprachen aufbauen (am 2026-12-15 dauerte das 41 s):

   ```
   staxdocs index --all
   ```

2. Mit `--lang de` auf Deutsch suchen und lesen. Ohne `--lang` ist Englisch voreingestellt.

3. Für einen MCP-Client diesen Eintrag zur Liste der MCP-Server hinzufügen:

   ```json
   {"mcpServers":{"staxdocs":{"command":"staxdocs","args":["mcp"]}}}
   ```

   Die Einrichtung im Detail steht in der englischen README unter
   [Use from an MCP client](README.md#use-from-an-mcp-client).

## Beispiel: finden, lesen, zitieren

Eine Person fragt einen Agenten: „Repliziert STACKIT Block Storage meine Volumes zwischen
Verfügbarkeitszonen?“ Die folgenden Ausgaben
stammen aus einem echten Lauf und sind mit `jq` gekürzt.

1. Der Agent sucht den passenden Abschnitt:

   ```
   $ staxdocs find --json --lang de --limit 1 block storage replikation verfügbarkeitszonen 2>/dev/null \
       | jq '.hits[0] | {url, section}'
   {
     "url": "https://docs.stackit.cloud/de/products/storage/block-storage/basics/regions-and-availability-zones/#block-storage-regionen-und-azs",
     "section": "Block Storage Regionen und AZs"
   }
   ```

2. Der Agent liest den Abschnitt. Das Ergebnis enthält beide Datumsangaben:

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

   Das Markdown des Abschnitts enthält den Text der Seite und am Ende das Diagramm als
   Markdown-Bild mit absoluter URL.

3. Der Agent stützt seine Antwort auf diesen Text und nennt die Quelle. Die folgende Antwort
   zeigt beispielhaft, was ein Agent schreibt; sie stammt nicht von staxdocs:

   > Das hängt vom Speichertyp ab. Zwischen den Single-AZ-Speichersystemen („Block Storage
   > AZ“) findet keine Replikation statt. Die Metro-Systeme („Block Storage Metro“ und „Backup
   > Storage Metro“) sind jeweils über verschiedene AZs gespannt. Die Sicherungen liegen auf
   > einem Speichersystem, das physisch vom regulären Block Storage getrennt ist. Die Seite
   > zeigt diesen Aufbau für Region 1 in einem Diagramm.
   >
   > Quelle: https://docs.stackit.cloud/de/products/storage/block-storage/basics/regions-and-availability-zones/#block-storage-regionen-und-azs
   > (Seite zuletzt geändert am 2026-04-02, abgerufen am 2026-12-16). Diagramm:
   > https://docs.stackit.cloud/_astro/image2021-3-4_20-26-17.D5BebKBj_2kXduG.webp

staxdocs prüft nicht, was der Agent schreibt. Es gibt dem Agenten den genauen Text und die
Quelle dazu, damit die Person die Antwort prüfen kann.

## Grenzen der deutschen Suche

Gemessen am 2026-12-15:

- Die Suche ist auf Deutsch schwächer als auf Englisch. Auf einem selbst erstellten Testset von
  46 Anfragen (35 englische, 11 deutsche) liegt hit@1 auf Englisch bei 0,91 und auf Deutsch bei
  0,64. Das Testset ist klein; die Werte sind nur ein grober Anhaltspunkt.
- 178 Seiten unter `/de/` enthalten englischen Text, weil die deutsche Fassung fehlt.
- 29 deutsche URLs aus der Sitemap liefern HTTP 403.
- Wenn eine deutsche Suche nichts Passendes findet, kann der Agent dieselbe Frage auf Englisch
  stellen.

## Lizenz

MIT. Siehe [LICENSE](LICENSE).
