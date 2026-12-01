# go-weread

Pure-Go WeRead (微信读书) client: QR login, credentials, shelf/reader APIs,
highlights and private thoughts. No Node.js and no weread-omni.

The protocol follows the MIT-licensed
[`teng-lin/weread-omni`](https://github.com/teng-lin/weread-omni) client
behavior and the public web-reader API used by InkBridge.

## Scope

- Mobile/E-Ink QR login (`StartLogin` / `Login`).
- Credentials at `~/.config/weread/credentials.json` (0600, atomic).
- Token refresh.
- Mobile notes: `AddBookmark`, `AddReview`.
- Web reader: cookies, shelf, chapters, shards, search, assets.
- Web read-only notes: `Bookmarks`, `Reviews` (full snapshot; no update/delete
  contract is claimed).

## Usage

```go
sess, err := weread.StartLogin(ctx, weread.LoginOptions{
    CredentialsPath: weread.CredentialsPath(),
})
if err != nil {
    return err
}
for _, row := range sess.QR() {
    fmt.Println(row)
}
<-sess.Done()
if err := sess.Err(); err != nil {
    return err
}
creds := sess.Credentials()

client, err := weread.NewMobileClient(*creds)
if err != nil {
    return err
}
err = client.AddBookmark(ctx, bookID, chapterUID, "1-20", "高亮")

// Read-only pull from the web reader session.
marks, err := sess.Bookmarks(bookID)
reviews, err := sess.Reviews(bookID)
fmt.Println(len(marks), len(reviews))
```

`Login` is the blocking convenience form. `StartLogin.QR()` returns terminal
half-block rows; callers can also use `QRLines` for a confirm URL.

## Status

The client is intentionally endpoint-specific. WeRead private APIs can change;
errors such as `-2041` mean an official client must complete a human
verification challenge. No fallback to Node/weread-omni is built in.

## Test

```bash
go test ./...
```

Live login and write tests require a real WeChat account and are not run in CI.

## License

MIT. Protocol behavior derived from weread-omni (MIT).
