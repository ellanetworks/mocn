import fs from "fs";
import path from "path";
import type { Plugin } from "vite";

const licenseFile = /^(licen[cs]e|copying|notice)/i;

function packageDir(id: string): string | undefined {
  const clean = id.replace(/^\0/, "").split("?")[0];
  const marker = "/node_modules/";
  const at = clean.lastIndexOf(marker);
  if (at < 0) {
    return undefined;
  }
  const rest = clean.slice(at + marker.length).split("/");
  const depth = rest[0].startsWith("@") ? 2 : 1;
  return clean.slice(0, at + marker.length) + rest.slice(0, depth).join("/");
}

export function thirdPartyNotices(extra: string[]): Plugin {
  return {
    name: "ella-third-party-notices",
    apply: "build",
    generateBundle(_options, bundle) {
      const dirs = new Set<string>();
      for (const output of Object.values(bundle)) {
        if (output.type !== "chunk") {
          continue;
        }
        for (const id of Object.keys(output.modules)) {
          const dir = packageDir(id);
          if (dir) {
            dirs.add(dir);
          }
        }
      }

      const sections: string[] = [];
      const missing: string[] = [];
      for (const dir of [...dirs].sort()) {
        const pkg = JSON.parse(
          fs.readFileSync(path.join(dir, "package.json"), "utf8"),
        );
        const files = fs
          .readdirSync(dir)
          .filter((f) => licenseFile.test(f))
          .sort();
        if (files.length === 0) {
          missing.push(`${pkg.name}@${pkg.version}`);
          continue;
        }
        const texts = files.map((f) =>
          fs.readFileSync(path.join(dir, f), "utf8").trim(),
        );
        sections.push(
          `${pkg.name} ${pkg.version} (${pkg.license})\n\n${texts.join("\n\n")}`,
        );
      }
      if (missing.length > 0) {
        this.error(`no license file in ${missing.join(", ")}`);
      }

      for (const file of extra) {
        sections.push(fs.readFileSync(file, "utf8").trim());
      }

      const rule = "\n\n" + "=".repeat(78) + "\n\n";
      this.emitFile({
        type: "asset",
        fileName: "THIRD_PARTY_NOTICES.txt",
        source: sections.join(rule) + "\n",
      });
    },
  };
}
