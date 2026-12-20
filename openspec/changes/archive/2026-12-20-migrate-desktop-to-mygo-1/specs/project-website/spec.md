# Spec Delta

## MODIFIED Requirements

### Requirement: Download guidance
The download section SHALL state the checksum verification file, the expected first-launch warnings for unsigned Windows and ad-hoc signed macOS packages, the Linux requirement of GTK 4.14 or later without WebKitGTK, and the manual one-time upgrade from 1.0.x.

#### Scenario: Reading download notes
- **WHEN** a visitor reads the download section in either locale
- **THEN** those notes are present and link `SHA256SUMS` and the release notes

#### Scenario: Checking Linux compatibility before download
- **WHEN** a visitor reads the Linux download information in English or Simplified Chinese, including with JavaScript disabled
- **THEN** the page identifies GTK 4.14 as the minimum and advises users of earlier versions to verify compatibility before upgrading
- **AND** it does not claim that a distribution with only GTK 3 can run the new release or that every installation method supplies the required runtime
