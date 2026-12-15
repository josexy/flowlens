/** English copy. Plain, user-facing language; details live in the user guide. */
export const en = {
  /** Language tag for `<html lang>` and Intl formatting. */
  lang: 'en',
  meta: {
    title: 'FlowLens — HTTP, WebSocket, and gRPC traffic inspector',
    description:
      'Capture HTTP, HTTPS, WebSocket, and gRPC traffic, inspect messages, and test APIs. FlowLens is free and open source for Windows, macOS, and Linux.',
  },
  nav: {
    skip: 'Skip to content',
    label: 'Main',
    home: 'FlowLens home',
    features: 'Features',
    howItWorks: 'How it works',
    download: 'Download',
    github: 'GitHub',
    otherLanguage: '中文',
    otherLanguageLabel: '简体中文版本',
  },
  hero: {
    title: 'See what your apps send and receive.',
    lead: 'Capture HTTP and HTTPS requests, WebSocket messages, and gRPC calls with FlowLens. See which app sent a request and how the server responded. Your captures stay on your computer.',
    download: 'Download',
    downloadFor: {
      windows: 'Download for Windows',
      macos: 'Download for macOS',
      linux: 'Download for Linux',
    },
    caption: 'Free and open source for Windows, macOS, and Linux',
    allDownloads: 'Other platforms and versions',
    viewOnGitHub: 'View on GitHub',
  },
  screenshot: {
    label: 'Screenshot theme',
    light: 'Light',
    dark: 'Dark',
    altLight: 'FlowLens in the light theme, showing a list of captured requests and the details of one request',
    altDark: 'FlowLens in the dark theme, showing a list of captured requests and the details of one request',
  },
  features: {
    title: 'Capture traffic and test APIs',
    lead: 'Find a request, inspect the response, and test your changes in one desktop app.',
    items: {
      capture: {
        title: 'Find requests by app',
        body: 'Identify local apps by name and icon. Filter traffic by app, host, or path. Pause recording without interrupting your connections.',
      },
      inspect: {
        title: 'Inspect requests and responses',
        body: 'Check headers, cookies, timing, and sizes. Follow live event streams, inspect form fields, and preview uploaded files as text, images, or hex.',
      },
      grpc: {
        title: 'Inspect and test gRPC calls',
        body: 'Spot failed gRPC calls even when HTTP returns 200. Use .proto files or server reflection to decode messages and make unary or streaming calls.',
      },
      replay: {
        title: 'Edit and replay',
        body: 'Edit and resend HTTP requests. Run Python scripts in the HTTP editor or exchange messages with a WebSocket server.',
      },
      rewrite: {
        title: 'Change traffic on the fly',
        body: 'Rewrite URLs, headers, queries, or text automatically. Use breakpoints to edit or abort live HTTP requests and responses. Native gRPC calls skip breakpoints.',
      },
      organize: {
        title: 'Save and share your work',
        body: 'Save HTTP, WebSocket, and gRPC drafts in collections. Reopen past sessions, import HAR files, or export traffic to HAR or CSV.',
      },
    },
  },
  howItWorks: {
    title: 'Get started in three steps',
    steps: [
      {
        title: 'Start capturing',
        body: 'Click Start Proxy, then set your browser or app to use the proxy at {address}. On Windows and macOS, FlowLens can set the system proxy for you.',
      },
      {
        title: 'Turn on HTTPS',
        body: 'To see encrypted traffic, open Settings › Proxy and trust the FlowLens certificate. On Windows and macOS, one button installs it.',
      },
      {
        title: 'Explore and replay',
        body: 'Double-click a row to see the request and response. To try a change, right-click an HTTP request and choose Edit.',
      },
    ],
    guide: 'Need help? Read the user guide',
  },
  download: {
    title: 'Download FlowLens',
    release: 'Version {version}, released {date}',
    releaseUnknown: 'Latest version',
    releaseNotes: "What's new",
    allReleases: 'All versions',
    detected: 'Your system',
    platforms: {
      windows: { name: 'Windows', detail: 'Installer' },
      macos: { name: 'macOS', detail: 'macOS {minimum} or later' },
      linux: { name: 'Linux', detail: 'Requires GTK 4.14 or later' },
    },
    assets: {
      'windows-x64': 'Most PCs (x64)',
      'windows-arm64': 'ARM PCs (ARM64)',
      'macos-arm64': 'Apple Silicon (M1 or later)',
      'macos-universal': 'Any Mac (Intel or Apple Silicon)',
      'linux-x64-deb': 'Debian, Ubuntu',
      'linux-x64-rpm': 'Fedora, RHEL',
      'linux-x64-tar': 'Other distributions',
      'linux-arm64-deb': 'Debian, Ubuntu',
      'linux-arm64-rpm': 'Fedora, RHEL',
      'linux-arm64-tar': 'Other distributions',
      'install-sh': 'install.sh',
      checksums: 'SHA256SUMS',
    },
    /** Primary button captions once the visitor's platform is known. */
    captions: {
      'windows-x64': 'Installer for most PCs (x64)',
      'windows-arm64': 'Installer for ARM PCs',
      'macos-arm64': 'For Macs with Apple Silicon',
      'macos-universal': 'For any Mac, Intel or Apple Silicon',
      'linux-x64': 'Choose a package for your distribution (x64)',
      'linux-arm64': 'Choose a package for your distribution (ARM64)',
      'linux-unknown': 'Choose a package for your distribution',
    },
    linuxArch: { x64: 'x64 (Intel or AMD)', arm64: 'ARM64' },
    installScript: 'For the .tar.gz, also download {script} into the same folder and run {command}.',
    notes: {
      title: 'Good to know',
      warning:
        "The Windows installer isn't code-signed and the Mac app isn't notarized by Apple, so your system may ask you to confirm the first time you open FlowLens.",
      updates:
        'Check for updates in the status bar. If you see “Open release page”, install the update manually. Upgrading from 1.0.x requires a one-time manual install. Your data is kept.',
      linux: 'FlowLens 2.0.4 for Linux uses GTK 3. Starting with 2.1.0, Linux builds require GTK 4.14 or later. Neither requires WebKitGTK. Older updaters may skip the GTK check. Verify your GTK version before updating. If it’s too old or unknown, keep your current version.',
      checksums: { before: 'Want to verify your download? Compare it with the ', link: 'SHA-256 checksums', after: '.' },
    },
  },
  privacy: {
    title: 'Your captures stay on your computer',
    lead: 'FlowLens saves captures, history, collections, and settings on your computer. Please use it responsibly.',
    points: [
      'Only inspect traffic on devices and networks you own or have permission to inspect.',
      'Review files for secrets before sharing. Optional HAR redaction masks common credentials but leaves Protobuf messages intact. Other exports are never redacted.',
      'Remove the FlowLens certificate from your system when you no longer need to see HTTPS traffic.',
    ],
    more: 'Read the security notes',
  },
  footer: {
    license: '{license} license',
    guide: 'User guide',
    releases: 'Release notes',
    issues: 'Report an issue',
    security: 'Security',
    github: 'GitHub',
  },
};

export type Dictionary = typeof en;
