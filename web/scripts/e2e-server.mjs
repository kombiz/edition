import { execFileSync, spawn } from "node:child_process";
import fs from "node:fs";
import { createServer } from "node:http";
import os from "node:os";
import path from "node:path";
import { DatabaseSync } from "node:sqlite";
import { fileURLToPath } from "node:url";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const webDir = path.resolve(__dirname, "..");
const repoRoot = path.resolve(webDir, "..");
const port = process.env.PLAYWRIGHT_PORT ?? "4173";
const addr = `127.0.0.1:${port}`;
const baseURL = `http://${addr}`;
// J12 pastes this feed's address, so it has to be known before the run.
const sharesPort = Number(port) + 1;

// Every run gets a fresh temp directory so no DB or archive state leaks across runs.
// Locally use ~/.cache/agent-tmp to avoid RAM-backed /tmp; in CI use os.tmpdir().
const tmpParent = process.env.CI
  ? os.tmpdir()
  : path.join(os.homedir(), ".cache", "agent-tmp");
fs.mkdirSync(tmpParent, { recursive: true });
const runDir = fs.mkdtempSync(path.join(tmpParent, "edition-e2e-"));
const dbPath = path.join(runDir, "edition.db");
const archiveDir = path.join(runDir, "tracked-stories");
fs.mkdirSync(archiveDir, { recursive: true });

function cleanup() {
  try {
    fs.rmSync(runDir, { recursive: true, force: true });
  } catch {
    // Best-effort temp cleanup.
  }
}

function resolveBinary() {
  const prebuilt = process.env.EDITION_E2E_BIN;
  if (prebuilt && fs.existsSync(prebuilt)) {
    return prebuilt;
  }
  const distIndex = path.join(webDir, "dist", "index.html");
  if (!fs.existsSync(distIndex)) {
    execFileSync("npm", ["run", "build"], { cwd: webDir, stdio: "inherit" });
  }
  const built = path.join(runDir, "edition");
  execFileSync(
    "go",
    ["build", "-tags", "embed", "-o", built, "./cmd/edition"],
    {
      cwd: repoRoot,
      env: { ...process.env, CGO_ENABLED: "0" },
      stdio: "inherit",
    },
  );
  return built;
}

async function waitForHealth(url, timeoutMs = 20_000) {
  const deadline = Date.now() + timeoutMs;
  let lastErr = "no response";
  while (Date.now() < deadline) {
    try {
      const res = await fetch(`${url}/api/health`, {
        signal: AbortSignal.timeout(2_000),
      });
      if (res.ok) return;
      lastErr = `HTTP ${res.status}`;
    } catch (err) {
      lastErr = String(err);
    }
    await new Promise((r) => setTimeout(r, 150));
  }
  throw new Error(`Edition health check failed at ${url}: ${lastErr}`);
}

function serverEnv(listenAddr, llmBaseURL, intakedURL, karakeepURL) {
  return {
    ...process.env,
    EDITION_DB_PATH: dbPath,
    EDITION_ARCHIVE_DIR: archiveDir,
    EDITION_FEATURE_LIST_VIEW: "true",
    EDITION_FEATURE_STORY_COPIES: "true",
    EDITION_FEATURE_INTAKED: "true",
    EDITION_INTAKED_URL: intakedURL ?? "",
    EDITION_INTAKED_AUTH_TOKEN: "fixture",
    EDITION_FEATURE_SOCIAL_MOST_SHARED: "true",
    EDITION_FEATURE_SOCIAL_BRIEF: "true",
    EDITION_FEATURE_AI_HEADLINES: "true",
    EDITION_FEATURE_AI_TAGS: "true",
    EDITION_FEATURE_PERSONAL_TAGS: "true",
    EDITION_FEATURE_PINNED_VIEWS: "true",
    EDITION_FEATURE_STORY_GRAPH: "true",
    EDITION_FEATURE_TRACKED_UPDATES: "true",
    EDITION_FEATURE_FOLLOWED_UPDATES: "true",
    EDITION_FEATURE_WEEKLY_BRIEFING: "true",
    EDITION_FEATURE_SUBJECT_FOLLOWS: "true",
    EDITION_FEATURE_TAG_TAXONOMY: "true",
    EDITION_EMBED_MODEL: "fixture-embed",
    EDITION_ARCHIVE_FULL_TEXT: "true",
    EDITION_EXPORT_WEBHOOK_URL: "",
    EDITION_EXPORT_WEBHOOK_SECRET: "",
    EDITION_ADDR: listenAddr,
    EDITION_AUTH_DISABLED: "true",
    EDITION_PUBLIC_URL: baseURL,
    EDITION_POLLER_WORKERS: "1",
    EDITION_ALLOW_PRIVATE_FEEDS: "true",
    EDITION_EMBED_BACKFILL: "false",
    LUNAROUTE_API_KEY: "",
    LUNAROUTE_BASE_URL: "",
    EDITION_EMBED_PROVIDER: "",
    EDITION_EMBED_BASE_URL: "",
    EDITION_EMBED_API_KEY: "",
    EDITION_DECIDER_PROVIDER: "",
    EDITION_DECIDER_BASE_URL: "",
    EDITION_DECIDER_API_KEY: "",
    EDITION_LLM_PROVIDER: "",
    EDITION_LLM_BASE_URL: llmBaseURL ?? "",
    EDITION_LLM_API_KEY: llmBaseURL ? "fixture" : "",
    OLLAMA_API_KEY: "",
    EDITION_OIDC_ISSUER: "",
    EDITION_LITELLM_API_KEY: "",
    EDITION_FEATURE_KARAKEEP_NOTES: "true",
    EDITION_KARAKEEP_API_KEY: "fixture",
    EDITION_KARAKEEP_URL: karakeepURL ?? "",
  };
}

function seedFixtureDB(karakeepURL) {
  const now = new Date();
  const iso = (minutesAgo) =>
    new Date(now.getTime() - minutesAgo * 60_000).toISOString();

  const db = new DatabaseSync(dbPath);
  try {
    db.exec("BEGIN IMMEDIATE");

    // Seed paused feeds so the poller never dials out.
    const insertFeed = db.prepare(`
      INSERT INTO feeds (url, site_url, title, kind, paused)
      VALUES (?, ?, ?, 'rss', 1)
    `);
    const f1 = Number(
      insertFeed.run(
        "https://fixture.invalid/verge.xml",
        "https://fixture.invalid/verge",
        "The Verge",
      ).lastInsertRowid,
    );
    const f2 = Number(
      insertFeed.run(
        "https://fixture.invalid/ars.xml",
        "https://fixture.invalid/ars",
        "Ars Technica",
      ).lastInsertRowid,
    );

    const insertArticle = db.prepare(`
      INSERT INTO articles (
        feed_id, guid, url, title, author,
        content_html, content_text, extracted_html, extracted_text,
        extraction_status, published_at, fetched_at, is_read, is_saved
      ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'ok', ?, ?, 0, 0)
    `);
    const a1 = Number(
      insertArticle.run(
        f1,
        "e2e-guid-1",
        "https://fixture.invalid/verge/open-grid-storage",
        "Utilities expand grid battery storage ahead of summer peak",
        "Alex Rivera",
        "<p>Regional grid operators added record battery capacity to stabilize peak load.</p>",
        "Regional grid operators added record battery capacity to stabilize peak load.",
        "<p>Regional grid operators added record battery capacity to stabilize peak load across three interconnects.</p>",
        "Regional grid operators added record battery capacity to stabilize peak load across three interconnects.",
        iso(90),
        iso(85),
      ).lastInsertRowid,
    );
    const a2 = Number(
      insertArticle.run(
        f2,
        "e2e-guid-2",
        "https://fixture.invalid/ars/grid-battery-costs",
        "Grid-scale battery costs fall 18 percent as deployments accelerate",
        "Samira Patel",
        "<p>New utility filings show four-hour lithium iron phosphate packs dropping 18 percent year over year.</p>",
        "New utility filings show four-hour lithium iron phosphate packs dropping 18 percent year over year.",
        "<p>New utility filings show four-hour lithium iron phosphate packs dropping 18 percent year over year.</p>",
        "New utility filings show four-hour lithium iron phosphate packs dropping 18 percent year over year.",
        iso(60),
        iso(55),
      ).lastInsertRowid,
    );

    const standaloneID = Number(
      insertArticle.run(
        f2,
        "e2e-guid-storage",
        "https://fixture.invalid/ars/grid-storage-pilot",
        "County approves a pilot project for battery storage",
        "Samira Patel",
        "<p>A county will test batteries at two substations.</p>",
        "A county will test batteries at two substations.",
        "",
        "",
        iso(180),
        iso(175),
      ).lastInsertRowid,
    );
    db.prepare(`
      INSERT INTO story_ai_enrichment (kind, target_id, ai_headline, ai_tags_json)
      VALUES ('article', ?, ?, ?)
    `).run(
      standaloneID,
      "County to test batteries at two substations",
      JSON.stringify(["grid-storage", "substations", "ai-safety-lawsuits"]),
    );

    const topicID = Number(
      db
        .prepare(
          `INSERT INTO topics (slug, name, description, status) VALUES ('technology', 'Technology', 'Energy, software, and infrastructure reporting', 'active')`,
        )
        .run().lastInsertRowid,
    );
    const assignTopic = db.prepare(
      `INSERT INTO article_topics (article_id, topic_id, confidence) VALUES (?, ?, 0.95)`,
    );
    assignTopic.run(a1, topicID);
    assignTopic.run(a2, topicID);
    assignTopic.run(standaloneID, topicID);
    db.prepare("INSERT INTO subject_follows (topic_id, followed_at) VALUES (?, ?)").run(topicID, iso(300));
    db.prepare("INSERT INTO subject_follows (tag, followed_at) VALUES ('grid-storage', ?)").run(iso(300));

    const clusterID = Number(
      db
        .prepare(
          `INSERT INTO story_clusters (
            headline, overview_md, overview_html,
            first_published_at, last_published_at,
            article_count, distinct_feed_count, overview_article_count, overview_updated_at
          ) VALUES (?, ?, ?, ?, ?, 2, 2, 2, ?)`,
        )
        .run(
          "Grid battery deployments accelerate as pack costs fall",
          "**Bottom line:** Utilities are adding record four-hour battery storage as pack costs fall 18 percent.\n\n- **Capacity surge:** Operators added storage across three interconnects.\n- **Cost drop:** LFP packs fell 18 percent year over year.",
          "<p><strong>Bottom line:</strong> Utilities are adding record four-hour battery storage as pack costs fall 18 percent.</p><ul><li><strong>Capacity surge:</strong> Operators added storage across three interconnects.</li><li><strong>Cost drop:</strong> LFP packs fell 18 percent year over year.</li></ul>",
          iso(90),
          iso(60),
          iso(50),
        ).lastInsertRowid,
    );

    db.prepare(`INSERT INTO story_ai_enrichment (kind, target_id, ai_tags_json)
      VALUES ('cluster', ?, '["ai-safety"]')`).run(clusterID);

    const linkCluster = db.prepare(
      `INSERT INTO story_cluster_articles (cluster_id, article_id) VALUES (?, ?)`,
    );
    linkCluster.run(clusterID, a1);
    linkCluster.run(clusterID, a2);

    db.prepare("UPDATE articles SET linked_urls = ? WHERE id = ?").run(
      JSON.stringify(["https://fixture.invalid/ars/grid-battery-costs"]),
      a1,
    );

    // Previous Coverage has a real cached result without calling a model.
    const earlierURL = "https://fixture.invalid/verge/battery-grid-pilots";
    const earlierTitle = "Grid operators start regional battery pilots";
    const earlierID = Number(
      insertArticle.run(
        f1, "e2e-grid-pilots", earlierURL, earlierTitle, "Alex Rivera",
        "<p>Operators will test grid storage.</p>", "Operators will test grid storage.",
        "", "", iso(3 * 24 * 60), iso(3 * 24 * 60 - 5),
      ).lastInsertRowid,
    );
    db.prepare("UPDATE articles SET is_read = 1 WHERE id = ?").run(earlierID);
    db.prepare(`
      INSERT INTO previous_coverage_cache (target_type, target_id, embedding_model, items_json)
      VALUES ('cluster', ?, 'fixture-embed', ?)
    `).run(clusterID, JSON.stringify([{
      kind: "article",
      id: earlierID,
      article_id: earlierID,
      headline: earlierTitle,
      url: earlierURL,
      feed_title: "The Verge",
      published_at: iso(3 * 24 * 60),
      is_read: true,
      source_count: 1,
    }]));

    // A push-only fixture source makes the Social Links scope available.
    db.prepare(`INSERT INTO social_sources (platform, account_id, handle, auth_mode)
      VALUES ('fixture', 'fixture', 'fixture', 'push_only')`).run();

    // Seed one followed Bluesky voice attached to the cluster & lead article.
    const accountID = Number(
      db
        .prepare(
          `INSERT INTO social_accounts (platform, remote_id, handle, display_name, is_followed, muted)
           VALUES ('bluesky', 'did:plc:e2efixture1', 'gridwatcher.bsky.social', 'Grid Watcher', 1, 0)`,
        )
        .run().lastInsertRowid,
    );
    const postID = Number(
      db
        .prepare(
          `INSERT INTO social_posts (platform, remote_id, author_id, post_url, text, like_count, repost_count, posted_at)
           VALUES ('bluesky', 'at://did:plc:e2efixture1/app.bsky.feed.post/1', ?, 'https://bsky.app/profile/gridwatcher.bsky.social/post/1', ?, 42, 11, ?)`,
        )
        .run(
          accountID,
          "Utility interconnection queues are finally clearing faster for four-hour battery projects.",
          iso(30),
        ).lastInsertRowid,
    );
    db.prepare(
      `INSERT INTO social_post_attachments (social_post_id, article_id, cluster_id, canonical_url, match_kind, confidence, is_substantive)
       VALUES (?, ?, ?, 'https://fixture.invalid/verge/open-grid-storage', 'link', 1.0, 1)`,
    ).run(postID, a1, clusterID);

    // Seed a separate, already-read tracked story so Capture starts untracked.
    const checkpoint = (minutesAgo) => iso(minutesAgo).replace(/Z$/, "000000Z");
    const reportID = Number(insertArticle.run(
      f2, "e2e-tracked-report", "https://fixture.invalid/ars/battery-pilot-report",
      "Battery pilot completes its first reliability test", "Samira Patel",
      "<p>The report covers the initial reliability trial.</p>",
      "The report covers the initial reliability trial.",
      "", "", iso(150), iso(145),
    ).lastInsertRowid);
    db.prepare("UPDATE articles SET is_read = 1 WHERE id = ?").run(reportID);
    // The older member normally ranks first by article richness.
    db.prepare("UPDATE articles SET extracted_text = ? WHERE id = ?").run(
      "Grid operators announced a regional trial to test battery storage at several substations.",
      earlierID,
    );
    const trackedID = Number(db.prepare(
      `INSERT INTO story_clusters (headline, first_published_at, last_published_at, article_count, distinct_feed_count)
       VALUES ('Regional battery pilots publish first results', ?, ?, 2, 2)`,
    ).run(iso(3 * 24 * 60), iso(150)).lastInsertRowid);
    const trackedMember = db.prepare(
      "INSERT INTO story_cluster_articles (cluster_id, article_id, added_at) VALUES (?, ?, ?)",
    );
    trackedMember.run(trackedID, earlierID, checkpoint(300));
    trackedMember.run(trackedID, reportID, checkpoint(145));
    assignTopic.run(reportID, topicID);
    db.prepare("INSERT INTO tracked_stories (kind, target_id, created_at) VALUES ('cluster', ?, ?)").run(trackedID, checkpoint(240));
    db.prepare(
      `INSERT INTO social_post_attachments (social_post_id, cluster_id, canonical_url, match_kind, confidence, is_substantive, created_at)
       VALUES (?, ?, 'https://fixture.invalid/ars/battery-pilot-report', 'link', 1.0, 1, ?)`,
    ).run(postID, trackedID, checkpoint(25));

    // Seed one dated Front Page edition with bulleted Top Stories + Technology topic brief.
    const editionID = Number(
      db
        .prepare(
          `INSERT INTO editions (cadence, title, period_start, period_end, summary_md, summary_html, source_article_count)
           VALUES ('edition', 'Fixture Morning Edition', ?, ?, ?, ?, 2)`,
        )
        .run(
          iso(360),
          iso(15),
          "- **Grid Storage Surge:** Utilities accelerated four-hour battery installations as pack costs dropped 18 percent.",
          "<ul><li><strong>Grid Storage Surge:</strong> Utilities accelerated four-hour battery installations as pack costs dropped 18 percent.</li></ul>",
        ).lastInsertRowid,
    );
    db.prepare(
      `INSERT INTO edition_topic_briefs (
        edition_id, topic_id, topic_name, topic_slug, topic_source,
        sort_order, summary_md, summary_html, cited_article_ids, story_count
      ) VALUES (?, ?, 'Technology', 'technology', 'auto', 0, ?, ?, ?, 1)`,
    ).run(
      editionID,
      topicID,
      "Battery storage deployments are accelerating.\n\n- **Lower costs:** Pack prices fell 18 percent across utility filings.",
      "<p>Battery storage deployments are accelerating.</p><ul><li><strong>Lower costs:</strong> Pack prices fell 18 percent across utility filings.</li></ul>",
      JSON.stringify([a1, a2]),
    );

    // A dedicated feed lets J5 scroll past the default page size without
    // marking the stories used by the other journeys read.
    const pagingFeed = insertFeed.run(
      "https://fixture.invalid/paging.xml",
      "https://fixture.invalid/paging",
      "Paging reports",
    ).lastInsertRowid;
    const addReport = db.prepare(`
      INSERT INTO articles (feed_id, guid, url, title, published_at)
      VALUES (?, ?, ?, ?, ?)
    `);
    for (let i = 1; i <= 55; i++) {
      addReport.run(pagingFeed, `report-${i}`, `https://fixture.invalid/paging/${i}`,
        `Paging report ${i}`, iso(1440 + i));
    }

    // J8 searches Saved for this one. It is old, read and already saved, so the
    // other journeys never meet it.
    const ferryFeed = insertFeed.run(
      "https://fixture.invalid/harbor.xml",
      "https://fixture.invalid/harbor",
      "Harbor Ledger",
    ).lastInsertRowid;
    db.prepare(`
      INSERT INTO articles (
        feed_id, guid, url, canonical_url, title, author, content_text, extraction_status, source_meta,
        published_at, fetched_at, is_read, read_at, read_story, is_saved, saved_at
      ) VALUES (?, 'e2e-ferry', 'https://fixture.invalid/harbor/quiet-ferries', 'https://fixture.invalid/harbor/quiet-ferries', ?, 'Priya Raman', ?, 'ok', ?, ?, ?, 1, ?, 1, 1, ?)
    `).run(
      ferryFeed,
      "Island route tries electric ferries",
      "Two electric boats start on the island route in spring.",
      JSON.stringify({ note: "Compare with the lake crossing" }),
      iso(6 * 24 * 60),
      iso(6 * 24 * 60),
      iso(5 * 24 * 60),
      iso(5 * 24 * 60),
    );
    const dockID = db.prepare(
      `INSERT INTO social_accounts (platform, remote_id, handle, display_name, is_followed, muted)
       VALUES ('bluesky', 'did:plc:e2efixture2', 'dockside.bsky.social', 'Dockside', 1, 0)`,
    ).run().lastInsertRowid;
    const dockPostID = db.prepare(
      `INSERT INTO social_posts (platform, remote_id, author_id, post_url, text, posted_at)
       VALUES ('bluesky', 'at://did:plc:e2efixture2/app.bsky.feed.post/1', ?, 'https://bsky.app/profile/dockside.bsky.social/post/1',
         'The night crossings were so quiet you could hear the gulls.', ?)`,
    ).run(dockID, iso(6 * 24 * 60)).lastInsertRowid;
    db.prepare(
      `INSERT INTO social_post_attachments (social_post_id, article_id, canonical_url, match_kind)
       SELECT ?, id, url, 'link' FROM articles WHERE guid = 'e2e-ferry'`,
    ).run(dockPostID);
    db.prepare(`INSERT INTO story_ai_enrichment (kind, target_id, ai_tags_json)
      SELECT 'article', id, '["ferries"]' FROM articles WHERE guid = 'e2e-ferry'`).run();
    // Two copies whose stories are gone. Only one has the article's tag.
    for (const [target, title, tag] of [[9001, "Harbor plans a ferry charging pier", "ferries"], [9002, "Museum extends its winter hours", "museums"]]) {
      const copyID = db.prepare(
        `INSERT INTO story_copies (kind, target_id, version, title, tags, evidence_hash, created_at)
         VALUES ('article', ?, 1, ?, ?, 'fixture', ?)`,
      ).run(target, title, JSON.stringify([tag]), iso(5 * 24 * 60)).lastInsertRowid;
      db.prepare(
        `INSERT INTO story_copy_parts (copy_id, kind, title, url, publisher, body, kept)
         VALUES (?, 'source', ?, 'https://fixture.invalid/harbor/copy', 'Harbor Ledger', 'Kept for the tag journey.', 'feed')`,
      ).run(copyID, title);
    }

    // Pages from a Karakeep list, for J15. They are read already, so no other
    // journey meets them in Unread. Karakeep answers for the first one only.
    const karakeepFeed = insertFeed.run(
      `${karakeepURL}/api/v1/rss/lists/fixture?token=fixture`, karakeepURL, "Karakeep reading list",
    ).lastInsertRowid;
    for (const [guid, title, text] of [
      ["kk-page", "Rooftop gardens cool the old market", "Beds of thyme and sedum now cover the market roof. The hall below stays four degrees cooler in July."],
      ["kk-broken", "Night buses return to the hill towns", "Two night buses will serve the hill towns again from March."],
    ]) {
      const id = insertArticle.run(
        karakeepFeed, guid, `https://fixture.invalid/shared/${guid}`, title, "Noor Haddad",
        `<p>${text}</p>`, text, "", "", iso(8 * 24 * 60), iso(8 * 24 * 60),
      ).lastInsertRowid;
      db.prepare("UPDATE articles SET is_read = 1, read_at = ? WHERE id = ?").run(iso(7 * 24 * 60), id);
    }

    db.exec("COMMIT");
  } catch (err) {
    db.exec("ROLLBACK");
    throw err;
  } finally {
    db.close();
  }
}

async function main() {
  const bin = resolveBinary();

  // Boot once briefly so Edition applies all embedded migrations cleanly.
  const initProc = spawn(bin, ["serve"], {
    cwd: runDir,
    env: serverEnv(addr),
    stdio: "ignore",
  });
  try {
    await waitForHealth(baseURL);
  } finally {
    initProc.kill("SIGTERM");
    await new Promise((resolve) => initProc.once("exit", resolve));
  }

  // Stands in for Karakeep. J15 reads one bookmark, and the other one fails.
  // Saves from tracked stories are accepted and dropped.
  const karakeep = createServer((req, res) => {
    const json = (status, body) => res.writeHead(status, { "Content-Type": "application/json" }).end(JSON.stringify(body));
    if (req.headers.authorization !== "Bearer fixture") return json(401, {});
    if (req.method !== "GET") return json(200, { id: "fixture-saved" });
    const route = new URL(req.url, "http://fixture").pathname.replace("/api/v1/bookmarks/", "");
    if (route.startsWith("kk-broken")) return json(500, {});
    if (route === "kk-page") {
      return json(200, {
        id: "kk-page", archived: true, note: "Ask the co-op if our roof could carry this.",
        tags: [["Roof Ideas", "human"], ["edition-story", "human"], ["urban-heat", "human"], ["Gardening", "ai"]]
          .map(([name, attachedBy]) => ({ id: name, name, attachedBy })),
      });
    }
    if (route === "kk-page/highlights") {
      return json(200, { highlights: [
        { text: "The hall below stays four degrees cooler in July.", note: "Find the source for this.", startOffset: 52 },
        { text: "Beds of thyme and sedum", note: null, startOffset: 0 },
      ] });
    }
    return json(404, {});
  });
  await new Promise((resolve) => karakeep.listen(0, "127.0.0.1", resolve));
  const karakeepURL = `http://127.0.0.1:${karakeep.address().port}`;

  seedFixtureDB(karakeepURL);

  // Stands in for intaked. POST /ingest refuses each first send and first update
  // once so J10 can try again and verify same-story updates; read/search routes
  // serve fixture documents (including an edition source entry that Edition must
  // hide) so J14 can search and read inline.
  const refused = new Set();
  const storySourceIds = new Map();
  const intakedIso = (minutesAgo) => new Date(Date.now() - minutesAgo * 60_000).toISOString();
  const intakedDocs = [
    {
      document_id: "intaked-note-1",
      source: "notes",
      title: "Grid battery field notes",
      url: "https://fixture.invalid/notes/grid-battery",
      author: "Sam Rivera",
      published_at: intakedIso(12 * 60),
      ingested_at: intakedIso(11 * 60),
      summary: "Overnight reserve stayed steady across three cold nights.",
      tags: ["grid-storage"],
      snippet: "Overnight reserve held at 11 percent during the coastal trial.",
      text: "Full field notes from the coastal battery trial.\n\nOvernight reserve held at 11 percent across three cold nights without backup diesel.",
    },
    {
      document_id: "intaked-perplexity-1",
      source: "perplexity",
      title: "Coastal power grid overview",
      url: "https://fixture.invalid/perplexity/coastal-grid",
      author: "",
      published_at: intakedIso(24 * 60),
      ingested_at: intakedIso(23 * 60),
      summary: "Regional transmission upgrades finish in spring.",
      tags: ["energy"],
      snippet: "Transmission upgrades and battery substations finish in spring.",
      text: "Regional transmission upgrades and battery substations finish in spring.",
    },
    {
      document_id: "intaked-edition-own-1",
      source: "edition",
      title: "Edition sent story copy",
      url: "https://fixture.invalid/edition/own-copy",
      author: "",
      published_at: intakedIso(6 * 60),
      ingested_at: intakedIso(5 * 60),
      summary: "Should stay hidden from Edition.",
      tags: [],
      snippet: "Overnight reserve from an Edition copy that must stay hidden.",
      text: "Edition own copy text.",
    },
  ];
  const intaked = createServer(async (req, res) => {
    const json = (status, body) => {
      res.writeHead(status, { "Content-Type": "application/json" }).end(JSON.stringify(body));
    };
    if (req.method === "GET" && req.url === "/stats") {
      json(200, {
        success: true,
        data: {
          by_source: [
            { source: "notes", count: 12, estimated: false },
            { source: "perplexity", count: 8, estimated: false },
            { source: "edition", count: 1, estimated: false },
          ],
        },
      });
      return;
    }
    if (req.method === "POST" && req.url === "/search") {
      let requestBody = "";
      for await (const chunk of req) requestBody += chunk;
      const parsed = JSON.parse(requestBody);
      const needle = String(parsed.query || "").toLowerCase();
      const sourceFilter = parsed.source ? String(parsed.source) : "";
      const matches = intakedDocs
        .filter((doc) => !sourceFilter || doc.source === sourceFilter)
        .filter((doc) => `${doc.title} ${doc.snippet} ${doc.text}`.toLowerCase().includes(needle))
        .map((doc) => ({
          document_id: doc.document_id,
          canonical_id: `${doc.source}:${doc.document_id}`,
          title: doc.title,
          source: doc.source,
          similarity: 0.92,
          chunk_text: doc.snippet,
          snippet_source: parsed.mode || "hybrid",
          url: doc.url,
        }));
      json(200, {
        success: true,
        data: { query: parsed.query, mode: parsed.mode || "hybrid", results: matches, count: matches.length },
      });
      return;
    }
    const recordMatch = req.method === "GET" && req.url?.match(/^\/records\/([^/]+)\/data$/);
    if (recordMatch) {
      const id = decodeURIComponent(recordMatch[1]);
      const doc = intakedDocs.find((entry) => entry.document_id === id);
      if (!doc) {
        res.writeHead(404).end();
        return;
      }
      json(200, {
        success: true,
        data: {
          resolved: { document_id: doc.document_id, canonical_id: `${doc.source}:${doc.document_id}`, matched_by: "document_id" },
          source_capture: {
            source: doc.source,
            url: doc.url,
            author: doc.author,
            published_at: doc.published_at,
            ingested_at: doc.ingested_at,
          },
          normalized: {
            title: doc.title,
            text_bytes: Buffer.byteLength(doc.text, "utf8"),
            word_count: doc.text.split(/\s+/).filter(Boolean).length,
            preview: doc.text.slice(0, 1200),
          },
          enrichment: { present: Boolean(doc.summary), summary: doc.summary, tags: doc.tags },
        },
      });
      return;
    }
    const downloadMatch = req.method === "GET" && req.url?.match(/^\/flow\/doc\/([^/]+)\/download\/stored$/);
    if (downloadMatch) {
      const id = decodeURIComponent(downloadMatch[1]);
      const doc = intakedDocs.find((entry) => entry.document_id === id);
      if (!doc) {
        res.writeHead(404).end();
        return;
      }
      res.writeHead(200, {
        "Content-Type": "text/plain; charset=utf-8",
        "Content-Disposition": `attachment; filename="${doc.document_id}-intaked.txt"`,
      }).end(doc.text);
      return;
    }
    const deleteMatch = req.method === "DELETE" && req.url?.match(/^\/documents\/edition\/([^/]+)$/);
    if (deleteMatch) {
      if (req.headers.authorization !== "Bearer fixture") {
        res.writeHead(401).end();
        return;
      }
      const id = decodeURIComponent(deleteMatch[1]);
      const attemptKey = `${id}:delete`;
      if (!refused.has(attemptKey)) {
        refused.add(attemptKey);
        res.writeHead(422).end();
        return;
      }
      refused.delete(attemptKey);
      let foundStory = null;
      for (const [story, savedId] of storySourceIds.entries()) {
        if (savedId === id) {
          foundStory = story;
          break;
        }
      }
      if (!foundStory) {
        json(404, { success: false, error: "not found" });
        return;
      }
      storySourceIds.delete(foundStory);
      json(200, {
        success: true,
        data: { canonical_id: `edition:${id}`, document_id: "fixture-document", status: "deleted" },
      });
      return;
    }
    let requestBody = "";
    for await (const chunk of req) requestBody += chunk;
    if (req.method !== "POST" || req.url !== "/ingest" || req.headers.authorization !== "Bearer fixture") {
      res.writeHead(401).end();
      return;
    }
    const body = JSON.parse(requestBody);
    const id = body.source_id;
    const story = body.meta?.edition_story ?? id;
    const alreadySent = storySourceIds.has(story);
    const attemptKey = `${id}:${alreadySent ? "update" : "create"}`;
    if (!refused.has(attemptKey)) {
      refused.add(attemptKey);
      res.writeHead(422).end();
      return;
    }
    refused.delete(attemptKey);
    const sameSource = !alreadySent || storySourceIds.get(story) === id;
    if (!alreadySent) storySourceIds.set(story, id);
    json(200, {
      success: true,
      data: {
        canonical_id: `edition:${id}`,
        document_id: sameSource ? "fixture-document" : "unexpected-second-document",
        status: alreadySent ? "updated" : "created",
      },
    });
  });
  await new Promise((resolve) => intaked.listen(0, "127.0.0.1", resolve));

  // Stands in for a Karakeep list with RSS on. The first page is new. The
  // second is the ferry story, which the reader already read in another feed.
  // Old enough never to lead a list, new enough for its first page.
  const sharedAt = new Date(Date.now() - 6 * 60 * 60_000).toUTCString();
  const shares = createServer((req, res) => {
    // Each run adds its own number, so a repeated run gets a new feed.
    if (!req.url?.startsWith("/shares.xml?token=fixture&run=")) {
      res.writeHead(404).end();
      return;
    }
    const item = (id, title, link) => `<item><guid isPermaLink="false">${id}</guid><title>${title}</title>
      <link>${link}</link><pubDate>${sharedAt}</pubDate>
      <description>${"The museum will open its galleries after dark. ".repeat(20)}</description></item>`;
    res.writeHead(200, { "Content-Type": "application/rss+xml" }).end(`<?xml version="1.0"?>
      <rss version="2.0"><channel><title>For Edition</title>
      ${item("share-1", "Museum tries a night tour", "https://fixture.invalid/museum/night-tour?utm_source=phone")}
      ${item("share-2", "Electric ferries on the island route", "https://fixture.invalid/harbor/quiet-ferries")}
      </channel></rss>`);
  });
  await new Promise((resolve) => shares.listen(sharesPort, "127.0.0.1", resolve));

  const provider = createServer(async (req, res) => {
    if (req.method !== "POST" || req.url !== "/responses") {
      res.writeHead(404).end();
      return;
    }
    let requestBody = "";
    for await (const chunk of req) requestBody += chunk;
    const request = JSON.parse(requestBody);
    if (!request.instructions?.startsWith("Summarize the most reposted social posts") ||
        !request.input?.includes("Utility interconnection queues")) {
      res.writeHead(422).end();
      return;
    }
    res.writeHead(200, { "Content-Type": "application/json" }).end(JSON.stringify({
      output: [{ type: "message", content: [{ text: JSON.stringify({
        takeaways: [{ text: "Grid Watcher reports faster utility interconnections.", sources: [1] }],
      }) }] }],
    }));
  });
  await new Promise((resolve) => provider.listen(0, "127.0.0.1", resolve));
  const llmBaseURL = `http://127.0.0.1:${provider.address().port}`;

  const liveProc = spawn(bin, ["serve"], {
    cwd: runDir,
    env: serverEnv(addr, llmBaseURL, `http://127.0.0.1:${intaked.address().port}`, karakeepURL),
    stdio: "inherit",
  });

  const forward = (sig) => {
    liveProc.kill(sig);
  };
  process.on("SIGINT", () => forward("SIGINT"));
  process.on("SIGTERM", () => forward("SIGTERM"));

  liveProc.on("exit", (code) => {
    provider.close();
    intaked.close();
    karakeep.close();
    shares.close();
    cleanup();
    process.exit(code ?? 0);
  });
}

main().catch((err) => {
  console.error(err);
  cleanup();
  process.exit(1);
});
