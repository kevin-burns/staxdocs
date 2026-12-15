# GitHub repository settings for staxdocs

Kevin runs these steps at launch. The repository is `github.com/kevin-burns/staxdocs`. It is
private until launch.

## Description

One line. It says "unofficial".

    Unofficial CLI and MCP server to search and read the STACKIT product docs (EN and DE), with JSON output for agents

## Topics

Lowercase and hyphenated. The limit is 20. This list has 11.

- `stackit`
- `documentation`
- `cli`
- `golang`
- `bm25`
- `full-text-search`
- `llm`
- `ai-agents`
- `mcp`
- `model-context-protocol`
- `unofficial`

Each topic is true today. `mcp` and `model-context-protocol` are in the list because
`staxdocs mcp` is a local MCP server. `claude` is not in the list, because the tool is not
specific to Claude.

## Set the description and topics

1. Sign in with `gh auth login`, as the owner of the repository.
2. Run this command:

        gh repo edit kevin-burns/staxdocs \
          --description "Unofficial CLI and MCP server to search and read the STACKIT product docs (EN and DE), with JSON output for agents" \
          --add-topic stackit \
          --add-topic documentation \
          --add-topic cli \
          --add-topic golang \
          --add-topic bm25 \
          --add-topic full-text-search \
          --add-topic llm \
          --add-topic ai-agents \
          --add-topic mcp \
          --add-topic model-context-protocol \
          --add-topic unofficial

3. Check the result:

        gh repo view kevin-burns/staxdocs --json description,repositoryTopics

## Enable private vulnerability reporting

`SECURITY.md` tells people to use GitHub private vulnerability reporting. The setting must be
on, or the instruction fails.

1. Open the repository on GitHub.
2. Select **Settings**.
3. Select **Advanced Security**. If the menu name is different, look for **Private
   vulnerability reporting**.
4. Select **Enable** for private vulnerability reporting.
5. Open the **Security** tab. Check that **Report a vulnerability** appears.

## Upload the social preview

This step is manual. `gh repo edit` has no option for it, and this file does not claim that
any other command does.

1. Make the social card image. It must say "unofficial". It must not use the STACKIT logo or
   brand colours. The file is `docs/img/social-preview.png` (1280×640). A 1200×630 JPEG is
   `docs/img/social-preview-og.jpg`.
2. Open the repository on GitHub. Select **Settings**.
3. Find **Social preview** on the **General** page.
4. Select **Edit**. Select **Upload an image**.
5. Choose the image file.
6. Check the preview. Paste the repository URL in a private chat or a draft post and look at
   the card.

GitHub gives the required image size and file size on the upload page. Read them there. This
file does not repeat them, because GitHub can change them.

## Before the repository goes public

1. Check that the README says "unofficial" in its first lines.
2. Check that `LICENSE` is present.
3. Check that no fetched STACKIT documentation is in the repository. The cache lives outside
   the repository.
4. Change the visibility only when you are ready:

        gh repo edit kevin-burns/staxdocs --visibility public --accept-visibility-change-consequences
