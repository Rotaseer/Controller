import { loadEnv } from "vite";
import { defineConfig, type Plugin } from "vitest/config";

// Link preview tags need absolute URLs, so they are only added when the
// public demo URL is known (set by the Pages workflow).
function socialPreview(siteUrl?: string): Plugin {
  return {
    name: "social-preview",
    transformIndexHtml() {
      if (!siteUrl) return [];
      const url = siteUrl.endsWith("/") ? siteUrl : `${siteUrl}/`;
      const meta = (attrs: Record<string, string>) => ({ tag: "meta", attrs, injectTo: "head" as const });
      return [
        { tag: "link", attrs: { rel: "canonical", href: url }, injectTo: "head" },
        meta({ property: "og:type", content: "website" }),
        meta({ property: "og:title", content: "Rotaseer: every secret from your cloud and cluster in one place" }),
        meta({ property: "og:description", content: "Rotaseer syncs secrets from AWS, Azure, Vault and Google Cloud into Kubernetes Secrets, shows where each one lives and who reads it without showing values, and encrypts files on your machine." }),
        meta({ property: "og:url", content: url }),
        meta({ property: "og:image", content: `${url}og-image.png` }),
        meta({ property: "og:image:width", content: "1200" }),
        meta({ property: "og:image:height", content: "630" }),
        meta({ name: "twitter:card", content: "summary_large_image" }),
      ];
    },
  };
}

export default defineConfig(({ mode }) => ({
  plugins: [socialPreview(loadEnv(mode, ".", "DEMO_").DEMO_SITE_URL)],
  server: {
    proxy: {
      "/api": "http://127.0.0.1:8080",
    },
  },
  test: {
    environment: "jsdom",
    restoreMocks: true,
    // Tests pick their own mode, so the build environment must not leak in.
    env: { VITE_DEMO_MODE: "false" },
  },
}));
