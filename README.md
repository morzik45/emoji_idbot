# emoji_idbot

A minimal Telegram bot that replies with custom emoji IDs from incoming messages.

## Requirements

- Go 1.22+ (for local run)
- Docker (optional)

## Run locally

```bash
export TELEGRAM_BOT_TOKEN=your_bot_token

go run ./main.go
```

## Build and run in Docker

```bash
docker build -t emoji-idbot .

docker run --rm -e TELEGRAM_BOT_TOKEN=your_bot_token emoji-idbot
```

## Notes

- The bot uses long polling (`getUpdates`).
- It replies with one or more `<tg-emoji emoji-id="...">...</tg-emoji>` tags wrapped in code blocks, and after a few blank lines adds a separate code block with the raw `emoji-id` for one-tap copy, including custom emoji from captions.
- If none are found, it replies with `custom_emoji_id not found`.
