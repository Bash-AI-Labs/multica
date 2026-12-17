"use client";

import { useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { RefreshCw } from "@multica/ui/icons";
import { Button } from "@multica/ui/components/ui/button";
import { Input } from "@multica/ui/components/ui/input";
import { Switch } from "@multica/ui/components/ui/switch";
import { memorySettingsOptions } from "@multica/core/memory/queries";
import {
  usePreviewMemoryImport,
  useReconcileMemory,
  useRunMemoryImport,
  useUpdateMemorySettings,
} from "@multica/core/memory/mutations";
import { useT } from "../../i18n";
import { SettingsCard, SettingsRow, SettingsSection } from "./settings-layout";

function dateOffset(days: number) {
  const date = new Date();
  date.setUTCDate(date.getUTCDate() + days);
  return date.toISOString().slice(0, 10);
}

export function MemorySettingsCard({
  wsId,
  canManage,
}: {
  wsId: string;
  canManage: boolean;
}) {
  const { t } = useT("memory");
  const query = useQuery(memorySettingsOptions(wsId));
  const update = useUpdateMemorySettings();
  const reconcile = useReconcileMemory();
  const preview = usePreviewMemoryImport();
  const runImport = useRunMemoryImport();
  const settings = query.data?.settings;
  const health = query.data?.health;
  const [maxResults, setMaxResults] = useState("3");
  const [maxTokens, setMaxTokens] = useState("1200");
  const [retention, setRetention] = useState("");
  const [from, setFrom] = useState(dateOffset(-30));
  const [to, setTo] = useState(dateOffset(1));

  useEffect(() => {
    if (!settings) return;
    setMaxResults(String(settings.retrieval_max_results));
    setMaxTokens(String(settings.retrieval_max_tokens));
    setRetention(settings.retention_days === null ? "" : String(settings.retention_days));
  }, [settings]);

  if (!settings || !health) return null;

  const saveNumber = (
    field: "retrieval_max_results" | "retrieval_max_tokens",
    raw: string,
    minimum: number,
  ) => {
    const value = Number(raw);
    if (Number.isFinite(value) && value >= minimum) {
      update.mutate({ [field]: Math.round(value) });
    }
  };

  return (
    <SettingsSection
      title={t(($) => $.settings.section_title)}
      description={t(($) => $.settings.section_description)}
    >
      <SettingsCard>
        <SettingsRow
          label={t(($) => $.settings.capture)}
          description={t(($) => $.settings.capture_description)}
        >
          <Switch
            aria-label={t(($) => $.settings.capture)}
            checked={settings.capture_enabled}
            disabled={!canManage || update.isPending}
            onCheckedChange={(capture_enabled) => update.mutate({ capture_enabled })}
          />
        </SettingsRow>
        <SettingsRow
          label={t(($) => $.settings.retrieval)}
          description={t(($) => $.settings.retrieval_description)}
        >
          <Switch
            aria-label={t(($) => $.settings.retrieval)}
            checked={settings.retrieval_enabled}
            disabled={!canManage || update.isPending}
            onCheckedChange={(retrieval_enabled) => update.mutate({ retrieval_enabled })}
          />
        </SettingsRow>
        <SettingsRow label={t(($) => $.settings.max_results)} size="code">
          <Input
            type="number"
            min={1}
            value={maxResults}
            disabled={!canManage}
            onChange={(event) => setMaxResults(event.target.value)}
            onBlur={() => saveNumber("retrieval_max_results", maxResults, 1)}
          />
        </SettingsRow>
        <SettingsRow label={t(($) => $.settings.max_tokens)} size="code">
          <Input
            type="number"
            min={1}
            value={maxTokens}
            disabled={!canManage}
            onChange={(event) => setMaxTokens(event.target.value)}
            onBlur={() => saveNumber("retrieval_max_tokens", maxTokens, 1)}
          />
        </SettingsRow>
        <SettingsRow label={t(($) => $.settings.retention_days)} size="code">
          <Input
            type="number"
            min={1}
            value={retention}
            placeholder={t(($) => $.settings.retention_forever)}
            disabled={!canManage}
            onChange={(event) => setRetention(event.target.value)}
            onBlur={() => {
              const value = retention.trim() ? Number(retention) : null;
              if (value === null || (Number.isFinite(value) && value >= 1)) {
                update.mutate({
                  retention_days: value === null ? null : Math.round(value),
                });
              }
            }}
          />
        </SettingsRow>
        <SettingsRow label={t(($) => $.settings.health)} align="start" size="text">
          <div className="space-y-2 text-body sm:text-right">
            <p>
              {t(($) => $.settings.last_sweep, {
                value: health.last_sweep_at || t(($) => $.settings.never),
              })}
            </p>
            <p className="text-caption text-muted-foreground">
              {health.pending_failures === 0 && health.gave_up === 0
                ? t(($) => $.settings.healthy)
                : `${t(($) => $.settings.pending_failures, { count: health.pending_failures })} · ${t(($) => $.settings.gave_up, { count: health.gave_up })}`}
            </p>
            {health.last_error ? <p className="text-caption text-destructive">{health.last_error}</p> : null}
            <Button
              size="sm"
              variant="outline"
              disabled={!canManage || reconcile.isPending}
              onClick={() => reconcile.mutate()}
            >
              <RefreshCw />
              {t(($) => $.actions.reconcile)}
            </Button>
          </div>
        </SettingsRow>
        <SettingsRow
          label={t(($) => $.settings.import_title)}
          description={t(($) => $.settings.import_description)}
          align="start"
          size="text"
        >
          <div className="space-y-3">
            <div className="grid grid-cols-2 gap-2">
              <label className="grid gap-1 text-caption text-muted-foreground">
                {t(($) => $.settings.from)}
                <Input type="date" value={from} disabled={!canManage} onChange={(event) => setFrom(event.target.value)} />
              </label>
              <label className="grid gap-1 text-caption text-muted-foreground">
                {t(($) => $.settings.to)}
                <Input type="date" value={to} disabled={!canManage} onChange={(event) => setTo(event.target.value)} />
              </label>
            </div>
            {preview.data ? (
              <p className="text-caption text-muted-foreground">
                {t(($) => $.settings.preview_tasks, { count: preview.data.tasks })} ·{" "}
                {t(($) => $.settings.preview_issues, { count: preview.data.issues })} ·{" "}
                {t(($) => $.settings.preview_existing, { count: preview.data.already_captured })}
              </p>
            ) : null}
            {runImport.data ? (
              <p className="text-caption text-muted-foreground">
                {t(($) => $.settings.import_result, {
                  imported: runImport.data.imported,
                  skipped: runImport.data.skipped,
                })}
              </p>
            ) : null}
            <div className="flex flex-wrap gap-2">
              <Button
                size="sm"
                variant="outline"
                disabled={!canManage || preview.isPending || !from || !to}
                onClick={() => preview.mutate({
                  from: `${from}T00:00:00Z`,
                  to: `${to}T00:00:00Z`,
                })}
              >
                {t(($) => $.actions.preview)}
              </Button>
              <Button
                size="sm"
                disabled={!canManage || runImport.isPending || !preview.data}
                onClick={() => runImport.mutate({
                  from: `${from}T00:00:00Z`,
                  to: `${to}T00:00:00Z`,
                })}
              >
                {t(($) => $.actions.run_import)}
              </Button>
            </div>
          </div>
        </SettingsRow>
      </SettingsCard>
    </SettingsSection>
  );
}
