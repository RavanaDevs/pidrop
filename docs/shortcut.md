# The "Send to PiDrop" Shortcut (iPhone and Mac)

iPhone web apps cannot appear in the iOS share sheet, so PiDrop uses a
Shortcut instead. Once built, sending a photo is: **Share › Send to PiDrop ›
pick a device**. On a Mac, the same Shortcut becomes a Finder Quick Action.

The Shortcut signs in with a **Shortcut token**, separate from the device's
own login, which you can replace or turn off at any time.

The examples use `https://drop.example.com`; use your own PiDrop address.

## 1. Create a token

On the iPhone, open PiDrop (the Home Screen app), then **Settings › iPhone and
Mac Shortcut › Create Shortcut token**. Copy the token: it is shown only once.
The same screen shows these steps with your address filled in.

Drops sent with the Shortcut appear as coming from the device that created
the token.

## 2. Build the Shortcut

In the Shortcuts app, create a new shortcut named **Send to PiDrop**.

1. In its details (the ⓘ button), turn on **Show in Share Sheet**. On a Mac,
   also turn on **Use as Quick Action**. Set it to receive **Images, Files,
   URLs and Text**.
2. Add **Get Contents of URL**:
   - URL: `https://drop.example.com/api/quick/targets`
   - Headers: `Authorization` = `Bearer <your token>`
3. Add **Split Text**, by New Lines. Then add **Choose from List**. This is
   the device picker.
4. Add **Get Type of** with *Shortcut Input*. Then add **If**, set to *Any*
   of these conditions: *Type is URL*, *Type is Text*.
5. In the **If** branch, add **Get Contents of URL**:
   - URL: `https://drop.example.com/api/quick/send`, method **POST**
   - Headers: the same `Authorization` header
   - Request Body: **Form**, with `to` (Text) = *Chosen Item* and
     `text` (Text) = *Shortcut Input*
6. In the **Otherwise** branch, add the same action, but with
   `file` (File) = *Shortcut Input* instead of `text`.
7. After **End If**, add **Show Notification** with *Contents of URL*. PiDrop
   answers with what it sent and where, such as "Sent IMG_0042.HEIC to
   MacBook."

Shortcuts sync through iCloud, so with the same Apple ID the Shortcut also
appears on your Mac. With **Use as Quick Action** on, it shows in Finder:
right-click a file, then **Quick Actions › Send to PiDrop**.

## What the endpoints accept

| Request | Answer |
| --- | --- |
| `GET /api/quick/targets` | Other devices' names, one per line. Names that clash get " (2)". |
| `POST /api/quick/send`, form fields `to` and `file` (one or more) | "Sent IMG_0042.HEIC to MacBook." |
| `POST /api/quick/send`, form fields `to` and `text` | "Sent the text to MacBook." |

Both need `Authorization: Bearer <token>`. Errors come back as plain text
with a 4xx status, for example when the token was replaced or turned off.

## Troubleshooting

- **"This Shortcut's token isn't valid"**: the token was replaced or turned
  off. Create a new one in Settings and paste it into both actions.
- **"There's no device called ..."**: a device was renamed. Run the Shortcut
  again and pick from the fresh list.
- **Nothing happens off your home Wi-Fi**: by design, PiDrop only answers
  on your home network.
