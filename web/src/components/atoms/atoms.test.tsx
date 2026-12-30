import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import {
  SidebarItemCard,
  StatusBadge,
  type StatusBadgeTone,
  UnderlineTabs,
  type UnderlineTabAccent,
  type UnderlineTabItem,
} from "./index";

describe("Layer-1 Shared Atoms (P0-UNIT-01)", () => {
  describe("StatusBadge", () => {
    const ALL_TONES: StatusBadgeTone[] = [
      "neutral",
      "info",
      "pass",
      "warn",
      "fail",
      "accent",
    ];

    it("defaults to neutral tone without dot or mono when optional props are omitted", () => {
      const html = renderToStaticMarkup(<StatusBadge>Tie</StatusBadge>);

      expect(html).toContain('class="atom-status-badge tone-neutral"');
      expect(html).toContain('data-tone="neutral"');
      expect(html).toContain(">Tie</span>");
      expect(html).not.toContain("atom-status-dot");
      expect(html).not.toContain("mono");
      expect(html).not.toContain('style="');
    });

    it("renders all 6 semantic tones cleanly with optional mono, dot, title, className, and testId", () => {
      for (const tone of ALL_TONES) {
        const html = renderToStaticMarkup(
          <StatusBadge
            tone={tone}
            mono
            dot
            title={`Status: ${tone}`}
            className="custom-pill"
            testId={`badge-${tone}`}
          >
            {`label-${tone}`}
          </StatusBadge>,
        );

        expect(html).toContain(
          `class="atom-status-badge tone-${tone} mono custom-pill"`,
        );
        expect(html).toContain(`data-tone="${tone}"`);
        expect(html).toContain(`data-testid="badge-${tone}"`);
        expect(html).toContain(`title="Status: ${tone}"`);
        expect(html).toContain(
          '<span class="atom-status-dot" aria-hidden="true"></span>',
        );
        expect(html).toContain(`label-${tone}`);
        expect(html).not.toContain('style="');
      }
    });
  });

  describe("UnderlineTabs", () => {
    const SAMPLE_TABS: UnderlineTabItem[] = [
      { id: "overview", label: "Overview", testId: "tab-overview" },
      { id: "diffs", label: "Diffs", badge: 4, testId: "tab-diffs" },
      { id: "evidence", label: "Evidence", badge: "NEW", testId: "tab-evidence" },
    ];

    const ALL_ACCENTS: UnderlineTabAccent[] = ["blue", "teal", "rose"];

    it("renders accessible tablist across blue, teal, and rose accents with active tab and badges", () => {
      for (const accent of ALL_ACCENTS) {
        const html = renderToStaticMarkup(
          <UnderlineTabs
            tabs={SAMPLE_TABS}
            activeId="diffs"
            onSelect={vi.fn()}
            accent={accent}
            ariaLabel="Section navigation"
            className="extra-tabs"
          />,
        );

        expect(html).toContain('role="tablist"');
        expect(html).toContain('aria-label="Section navigation"');
        expect(html).toContain(`data-accent="${accent}"`);
        expect(html).toContain('class="atom-underline-tabs extra-tabs"');

        expect(html).toContain(
          '<button type="button" role="tab" aria-selected="false" class="atom-underline-tab" data-testid="tab-overview"><span>Overview</span></button>',
        );
        expect(html).toContain(
          '<button type="button" role="tab" aria-selected="true" class="atom-underline-tab active" data-testid="tab-diffs"><span>Diffs</span><span class="atom-underline-tab-badge">4</span></button>',
        );
        expect(html).toContain(
          '<button type="button" role="tab" aria-selected="false" class="atom-underline-tab" data-testid="tab-evidence"><span>Evidence</span><span class="atom-underline-tab-badge">NEW</span></button>',
        );
        expect(html).not.toContain('style="');
      }
    });

    it("defaults accent to blue when omitted and supports numeric 0 badge", () => {
      const html = renderToStaticMarkup(
        <UnderlineTabs
          tabs={[{ id: "zero", label: "Zero", badge: 0 }]}
          activeId="zero"
          onSelect={vi.fn()}
          ariaLabel="Default accent tabs"
        />,
      );

      expect(html).toContain('data-accent="blue"');
      expect(html).toContain('<span class="atom-underline-tab-badge">0</span>');
      expect(html).not.toContain('style="');
    });
  });

  describe("SidebarItemCard", () => {
    it("renders clean 1-line mode with title fallback and inactive state", () => {
      const html = renderToStaticMarkup(
        <SidebarItemCard
          title="SKILL.md"
          onClick={vi.fn()}
          testId="file-card"
        />,
      );

      expect(html).toContain('type="button"');
      expect(html).toContain('class="sidebar-item-card"');
      expect(html).toContain('title="SKILL.md"');
      expect(html).toContain('data-testid="file-card"');
      expect(html).not.toContain("aria-current=");
      expect(html).not.toContain("is-multiline");
      expect(html).not.toContain("sidebar-item-subtitle");
      expect(html).not.toContain("sidebar-item-leading");
      expect(html).not.toContain("sidebar-item-trailing");
      expect(html).toContain(
        '<span class="sidebar-item-main"><span class="sidebar-item-title">SKILL.md</span></span>',
      );
      expect(html).not.toContain('style="');
    });

    it("renders 2-line mode with active, accentBar, bordered, leading, trailing, and custom titleAttr", () => {
      const html = renderToStaticMarkup(
        <SidebarItemCard
          title="strict-constraints"
          subtitle="v2 · suggestion"
          leading="📄"
          trailing={
            <StatusBadge tone="pass" mono>
              Win B
            </StatusBadge>
          }
          active
          accentBar
          bordered
          titleAttr="Version v2: strict-constraints"
          className="lineage-row"
          testId="version-card-v2"
          onClick={vi.fn()}
        />,
      );

      expect(html).toContain(
        'class="sidebar-item-card active has-accent-bar is-bordered is-multiline lineage-row"',
      );
      expect(html).toContain('aria-current="true"');
      expect(html).toContain('title="Version v2: strict-constraints"');
      expect(html).toContain('data-testid="version-card-v2"');
      expect(html).toContain(
        '<span class="sidebar-item-leading" aria-hidden="true">📄</span>',
      );
      expect(html).toContain(
        '<span class="sidebar-item-main"><span class="sidebar-item-title">strict-constraints</span><span class="sidebar-item-subtitle mono">v2 · suggestion</span></span>',
      );
      expect(html).toContain(
        '<span class="sidebar-item-trailing"><span class="atom-status-badge tone-pass mono" data-tone="pass">Win B</span></span>',
      );
      expect(html).not.toContain('style="');
    });
  });

  describe("N-10 Strict CSP Compliance", () => {
    it("emits zero inline style= attributes across combined atomic compositions", () => {
      const combinedHtml = renderToStaticMarkup(
        <div>
          <StatusBadge tone="info" dot mono>
            modify
          </StatusBadge>
          <UnderlineTabs
            tabs={[
              {
                id: "a",
                label: "Tab A",
                badge: <StatusBadge tone="warn">2</StatusBadge>,
              },
              { id: "b", label: "Tab B" },
            ]}
            activeId="a"
            accent="teal"
            ariaLabel="Combined tabs"
            onSelect={vi.fn()}
          />
          <SidebarItemCard
            title="Experiment #1"
            subtitle="claude-sonnet-4-6"
            leading="★"
            trailing={<StatusBadge tone="pass">Win B</StatusBadge>}
            active
            accentBar
            bordered
            onClick={vi.fn()}
          />
        </div>,
      );

      expect(combinedHtml).not.toContain('style="');
    });
  });
});
