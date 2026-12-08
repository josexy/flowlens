# Spec Delta

## MODIFIED Requirements

### Requirement: Message detail dialogs
The SSE message, WebSocket message, multipart part, and Python console entry details SHALL open in a dialog up to 960 px wide and at most 92% of the window width. A header row SHALL show the item's details on the left and icon actions with tooltips on the right. Below it, a bordered content area SHALL be as tall as 70% of the window, up to 720 px.

#### Scenario: Large window
- **WHEN** the user opens a message detail in a 1600×1000 window
- **THEN** the dialog is 960 px wide and its content area is 700 px tall

#### Scenario: Small window
- **WHEN** the user opens a message detail in a 900×600 window
- **THEN** the dialog is at most 828 px wide and its content area is 420 px tall

#### Scenario: Multipart part detail
- **WHEN** the user opens an image part in a 1600×1000 window
- **THEN** the dialog is 960 px wide, its header row shows the part's details with its view tabs and actions, and the image fills a 700 px tall content area

### Requirement: Detail dialog actions
A message detail dialog SHALL offer Wrap when its content is text, Copy when its content is text, and Save, as icon buttons with tooltips. Wrap SHALL start off each time the view opens, and SHALL be shown as pressed while on. Save SHALL be unavailable while a save from that dialog is in progress, and so SHALL the export of a hex selection in it.

#### Scenario: Binary WebSocket message
- **WHEN** the user opens a binary WebSocket message
- **THEN** only Save is offered

#### Scenario: Turning on wrap
- **WHEN** the user turns on Wrap in an SSE message detail
- **THEN** long lines wrap and the Wrap button shows as pressed

#### Scenario: Saving a binary message
- **WHEN** a save of a binary WebSocket message is in progress
- **THEN** Save and the hex view's Export are unavailable until it ends

#### Scenario: Multipart part actions
- **WHEN** the user opens an image or binary multipart part
- **THEN** only Save is offered, and while its save is in progress Save, the image's context-menu Save, and the hex view's Export are unavailable

#### Scenario: Multipart text file actions
- **WHEN** the user opens a text file multipart part
- **THEN** Wrap, Copy, and Save are offered, and Copy copies the whole file
