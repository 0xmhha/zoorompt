import React, { useState } from "react";
import type { HistorySearchItemDTO } from "../../api/schemas";
import { SidebarItemCard, StatusBadge, type StatusBadgeTone } from "../atoms";

export const HISTORY_PREVIEW_LIMIT = 6;

export interface HistorySearchQuery {
  q: string;
  kind?: string;
  model?: string;
  includeTutorials: boolean;
}

export interface ExplorerHistorySectionProps {
  historyItems: HistorySearchItemDTO[];
  historySearching?: boolean;
  defaultAdvFiltersOpen?: boolean;
  initialModelFilter?: string;
  initialIncludeTutorials?: boolean;
  defaultShowAllHistory?: boolean;
  onOpenHistoryHit: (item: HistorySearchItemDTO) => void;
  onSearchHistory: (query: HistorySearchQuery) => void;
}

export function resolveHistoryBadgeTone(value: string): StatusBadgeTone {
  switch (value.trim().toLowerCase()) {
    case "add":
      return "pass";
    case "modify":
      return "info";
    case "remove":
      return "fail";
    case "reorder":
      return "warn";
    default:
      return "neutral";
  }
}

export const ExplorerHistorySection: React.FC<ExplorerHistorySectionProps> = ({
  historyItems,
  historySearching = false,
  defaultAdvFiltersOpen = false,
  initialModelFilter = "",
  initialIncludeTutorials = false,
  defaultShowAllHistory = false,
  onOpenHistoryHit,
  onSearchHistory,
}) => {
  const [searchQuery, setSearchQuery] = useState("");
  const [kindFilter, setKindFilter] = useState("");
  const [modelFilter, setModelFilter] = useState(initialModelFilter);
  const [includeTutorials, setIncludeTutorials] = useState(
    initialIncludeTutorials,
  );
  const [historyExpanded, setHistoryExpanded] = useState(true);
  const [showAdvFilters, setShowAdvFilters] = useState(defaultAdvFiltersOpen);
  const [showAllHistory, setShowAllHistory] = useState(defaultShowAllHistory);

  const hasActiveAdvFilter = modelFilter.trim() !== "" || includeTutorials;

  const visibleHistoryItems = showAllHistory
    ? historyItems
    : historyItems.slice(0, HISTORY_PREVIEW_LIMIT);

  const submitSearch = (overrides?: Partial<HistorySearchQuery>) => {
    onSearchHistory({
      q: overrides?.q ?? searchQuery.trim(),
      kind: (overrides?.kind ?? kindFilter) || undefined,
      model: (overrides?.model ?? modelFilter).trim() || undefined,
      includeTutorials: overrides?.includeTutorials ?? includeTutorials,
    });
  };

  return (
    <section
      className="explorer-section"
      data-testid="explorer-section-history"
    >
      <button
        type="button"
        className="explorer-section-toggle"
        data-testid="explorer-history-toggle"
        aria-expanded={historyExpanded}
        title="Sentence & Word Change History"
        onClick={() => setHistoryExpanded((prev) => !prev)}
      >
        <span className="explorer-toggle-label">
          <span aria-hidden="true">{historyExpanded ? "▾" : "▸"}</span>{" "}
          <span>문장·단어 변경 이력</span>
        </span>
        <StatusBadge mono>{historyItems.length}</StatusBadge>
      </button>

      {historyExpanded && (
        <>
          <form
            className="stack-sm explorer-history-form"
            onSubmit={(e) => {
              e.preventDefault();
              submitSearch();
            }}
          >
            <input
              type="search"
              className="input-control"
              placeholder="Search sentence or word..."
              aria-label="Sentence history search"
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
            />
            <div className="row-inline explorer-history-primary-row">
              <select
                aria-label="Filter change kind"
                className="select-control select-compact mono"
                value={kindFilter}
                onChange={(e) => {
                  setKindFilter(e.target.value);
                  submitSearch({ kind: e.target.value });
                }}
              >
                <option value="">kind: all</option>
                <option value="add">add</option>
                <option value="remove">remove</option>
                <option value="modify">modify</option>
                <option value="reorder">reorder</option>
                <option value="format">format</option>
              </select>
              <button type="submit" className="btn btn-sm">
                <span>{historySearching ? "..." : "Search"}</span>
              </button>
            </div>

            <button
              type="button"
              className="explorer-adv-filter-toggle"
              data-testid="explorer-history-adv-filter-toggle"
              aria-expanded={showAdvFilters}
              onClick={() => setShowAdvFilters((prev) => !prev)}
            >
              <span>상세 필터</span>
              {hasActiveAdvFilter && (
                <span
                  className="adv-active-dot"
                  data-testid="explorer-history-adv-active-dot"
                  aria-hidden="true"
                />
              )}
              <span aria-hidden="true">{showAdvFilters ? "▾" : "▸"}</span>
            </button>

            {showAdvFilters && (
              <div
                className="explorer-history-adv-box"
                data-testid="explorer-history-adv-box"
              >
                <input
                  type="text"
                  className="input-control select-compact mono"
                  aria-label="Filter by model"
                  placeholder="model filter"
                  value={modelFilter}
                  onChange={(e) => setModelFilter(e.target.value)}
                />
                <label className="row-inline type-micro muted">
                  <input
                    type="checkbox"
                    checked={includeTutorials}
                    onChange={(e) => {
                      setIncludeTutorials(e.target.checked);
                      submitSearch({
                        includeTutorials: e.target.checked,
                      });
                    }}
                  />
                  <span>Include tutorials</span>
                </label>
              </div>
            )}
          </form>

          <div
            className="flat-list explorer-card-list mt-6"
            data-testid="explorer-history-list"
          >
            {historyItems.length === 0 ? (
              <p className="type-micro muted">No matching change units.</p>
            ) : (
              visibleHistoryItems.map((item, idx) => {
                const displayTitle = item.bText ?? item.aText ?? item.file;
                const badgeLabel = item.kind;
                const badgeTone = resolveHistoryBadgeTone(badgeLabel);
                return (
                  <SidebarItemCard
                    key={`${item.experimentId ?? "na"}-${item.changeUnitSeq}-${item.file}-${idx}`}
                    testId="explorer-history-row"
                    bordered
                    title={displayTitle}
                    titleAttr={
                      item.verdict
                        ? `${displayTitle} (${item.kind} · ${item.verdict})`
                        : displayTitle
                    }
                    trailing={
                      <StatusBadge tone={badgeTone} mono>
                        {badgeLabel}
                      </StatusBadge>
                    }
                    onClick={() => onOpenHistoryHit(item)}
                  />
                );
              })
            )}
          </div>

          {historyItems.length > HISTORY_PREVIEW_LIMIT && (
            <button
              type="button"
              className="explorer-more-btn"
              data-testid="explorer-history-more-btn"
              onClick={() => setShowAllHistory((prev) => !prev)}
            >
              {showAllHistory
                ? "간략히 보기"
                : `더 보기 (${historyItems.length - HISTORY_PREVIEW_LIMIT}건)`}
            </button>
          )}
        </>
      )}
    </section>
  );
};
