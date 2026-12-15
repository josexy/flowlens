import { describe, expect, it } from 'vitest';
import { en } from '../src/i18n/en';
import { zhCn } from '../src/i18n/zh-cn';

describe('download guidance', () => {
  for (const copy of [en, zhCn]) {
    it(`explains the GTK transition and other install precautions in ${copy.lang}`, () => {
      const { linux, updates, warning, checksums } = copy.download.notes;
      expect(copy.download.platforms.linux.detail).toContain('GTK 4.14');
      expect(linux).toMatch(/2\.0\.4.*GTK 3.*2\.1\.0.*GTK 4\.14/);
      expect(linux).toMatch(/Neither requires WebKitGTK|无需 WebKitGTK/);
      expect(linux).toMatch(/before updating|升级前/);
      expect(linux).toMatch(/keep your current version|保留当前版本/);
      expect(updates).toContain('1.0.x');
      expect(warning).toMatch(/Windows.*Mac.*Apple/);
      expect(checksums.link).toContain('SHA-256');
    });
  }
});
