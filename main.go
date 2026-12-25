package main

import (
	"errors"
	"fmt"
	"html"
	"log"
	"os"
	"reflect"
	"slices"
	"strings"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
	gofeed "github.com/mmcdole/gofeed"
	"github.com/painhardcore/zigreporter/word"
	"github.com/painhardcore/zigreporter/ziglang"
)

type FeedConfig struct {
	Template string   // Message template
	Fields   []string // Fields to use in the template
}

const (
	// ChatID is the ID of the Telegram chat to send messages to
	ChatID int64 = -1001533442735
)

// RSS feeds and their message format
var feeds = map[string]FeedConfig{
	"https://ziglang.org/news/index.xml":   {Template: "Ziglang News 📰:\n*%s*\n [read](%s)", Fields: []string{"Title", "Link"}},
	"https://ziglang.org/devlog/index.xml": {Template: "🆕 Devlog: [%s](%s)", Fields: []string{"Title", "Link"}},
}

// sendFunc posts a message to the chat.
type sendFunc func(text string, disablePreview bool) error

// getLastItem returns the last processed item, or "" if nothing was processed yet.
func getLastItem(url string) (string, error) {
	data, err := os.ReadFile("last" + string(os.PathSeparator) + getFileName(url))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("read last item: %w", err)
	}
	return string(data), nil
}

// Save the ID of the last processed item to the file
func setLastItem(url string, lastItem string) error {
	if err := os.WriteFile("last"+string(os.PathSeparator)+getFileName(url), []byte(lastItem), 0o644); err != nil {
		return fmt.Errorf("save last item: %w", err)
	}
	return nil
}

// Generate a file name based on the feed URL
func getFileName(url string) string {
	// replace all slashes in the URL with underscores
	return strings.ReplaceAll(url, "/", "_") + ".txt"
}

// Send a message to a Telegram chat
func sendMessage(botToken string, chatID int64, text string, disablePreview bool) error {
	bot, err := tgbotapi.NewBotAPI(botToken)
	if err != nil {
		return fmt.Errorf("create bot: %w", err)
	}
	msg := tgbotapi.NewMessage(chatID, text)
	msg.ParseMode = "Markdown"
	msg.DisableWebPagePreview = disablePreview
	if _, err := bot.Send(msg); err != nil {
		return fmt.Errorf("send message %q: %w", text, err)
	}
	return nil
}

// processFeed sends the feed items that are newer than the last processed one, oldest first.
// Progress is saved after every message, so a failure never repeats what was already sent.
func processFeed(fp *gofeed.Parser, url string, feedConfig FeedConfig, send sendFunc) error {
	feed, err := fp.ParseURL(url)
	if err != nil {
		return fmt.Errorf("fetch feed: %w", err)
	}
	if len(feed.Items) == 0 {
		fmt.Printf("Feed %s is empty.\n", url)
		return nil
	}

	lastItem, err := getLastItem(url)
	if err != nil {
		return err
	}

	// Items are ordered newest first, so everything before the last processed one is new.
	newItems := slices.IndexFunc(feed.Items, func(item *gofeed.Item) bool { return item.GUID == lastItem })
	if newItems == 0 {
		fmt.Printf("No new item found in feed %s\n", url)
		return nil
	}
	if newItems < 0 {
		// First run, or the item left the feed (the devlog appears to start over every year).
		// Send only the newest item to avoid flooding the chat with old ones.
		fmt.Printf("Last item %q is not in feed %s, sending only the newest\n", lastItem, url)
		newItems = 1
	}

	for _, item := range slices.Backward(feed.Items[:newItems]) {
		message := fmt.Sprintf(feedConfig.Template, getFieldValues(item, feedConfig.Fields)...)
		if err := send(message, false); err != nil {
			return err
		}
		if err := setLastItem(url, item.GUID); err != nil {
			return err
		}
	}
	return nil
}

// getFieldValues retrieves the values of the specified fields from a feed item.
// It takes an item of type *gofeed.Item and a slice of strings representing the fields to retrieve.
// It returns a slice of interface{} containing the values of the specified fields.
func getFieldValues(item *gofeed.Item, fields []string) []interface{} {
	fieldValues := make([]interface{}, len(fields))
	for i, fieldName := range fields {
		value := reflect.ValueOf(item).Elem().FieldByName(fieldName).Interface()
		if str, ok := value.(string); ok {
			value = html.UnescapeString(str)
		}
		fieldValues[i] = value
	}
	return fieldValues
}

// Escape Markdown special characters in a string
func escapeMarkdown(text string) string {
	for _, char := range []string{"_", "*", "[", "]", "(", ")", "~", "`", "#"} {
		text = strings.ReplaceAll(text, char, "\\"+char)
	}
	return text
}

func processDevZigVersions(send sendFunc) error {
	latestVersion, err := ziglang.GetLatestMasteVersion()
	if err != nil {
		return err
	}
	return announceVersion(latestVersion, send)
}

// announceVersion sends the version if it is newer than the stored one.
// The published index sometimes briefly goes back to an older build.
func announceVersion(latestVersion string, send sendFunc) error {
	lastStoredVersion, err := getLastItem(ziglang.ZigLangVerionsURL)
	if err != nil {
		return err
	}
	if !ziglang.IsNewer(latestVersion, lastStoredVersion) {
		fmt.Printf("Version %s is not newer than %s\n", latestVersion, lastStoredVersion)
		return nil
	}

	if err := send(generateMessage(latestVersion, lastStoredVersion), true); err != nil {
		return err
	}
	return setLastItem(ziglang.ZigLangVerionsURL, latestVersion)
}

func generateMessage(latestVersion, lastVersion string) string {
	partsLatest := strings.Split(latestVersion, "+")
	partsLast := strings.Split(lastVersion, "+")

	if len(partsLatest) != 2 || len(partsLast) != 2 {
		return fmt.Sprintf("🚀 New dev version: [%s](https://ziglang.org/download)", latestVersion)
	}

	latestCommitHash := partsLatest[1]
	lastCommitHash := partsLast[1]

	return fmt.Sprintf(
		"🚀 New %s dev version: [%s](https://ziglang.org/download) | [Changes](https://github.com/ziglang/zig/compare/%s...%s)",
		word.RandomReleaseWord(), partsLatest[0], lastCommitHash, latestCommitHash)
}

func main() {
	botToken := os.Getenv("TELEGRAM_BOT_TOKEN")
	if botToken == "" {
		fmt.Println("TELEGRAM_BOT_TOKEN is required")
		os.Exit(1)
	}

	send := func(text string, disablePreview bool) error {
		return sendMessage(botToken, ChatID, text, disablePreview)
	}
	fp := gofeed.NewParser()

	// A failing source must not stop the others.
	failed := false
	for url, feedConfig := range feeds {
		if err := processFeed(fp, url, feedConfig, send); err != nil {
			log.Printf("Error processing %s: %s", url, err)
			failed = true
		}
	}
	if err := processDevZigVersions(send); err != nil {
		log.Printf("Error processing dev versions: %s", err)
		failed = true
	}
	if failed {
		os.Exit(1)
	}
}
