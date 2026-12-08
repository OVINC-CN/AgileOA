import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useState } from 'react';

import type { PersonFilters } from '@/features/cpc-person/api';
import { personTimelineTemplateOptions } from '@/features/cpc-person/timeline-api';
import {
  timelineViewListOptions,
  timelineViewOptions,
  timelineViewStatisticsOptions,
} from '@/features/cpc-person/timeline-view-api';
import { ApiError } from '@/lib/api';
import { useTablePagination } from '@/lib/pagination';

const denied = (error: Error | null) =>
  error instanceof ApiError && [401, 403, 404].includes(error.status);

function useTimelineNodeResults({
  workspaceID,
  templateID,
  nodeID,
  filters,
  page,
  pageSize,
  enabled,
  canStatistics,
}: {
  workspaceID: string;
  templateID: number;
  nodeID: number;
  filters: PersonFilters;
  page: number;
  pageSize: number;
  enabled: boolean;
  canStatistics: boolean;
}) {
  const query = useQuery({
    ...timelineViewListOptions(workspaceID, templateID, nodeID, filters, page, pageSize),
    enabled,
    // 只在同一模板及节点重查时保留结果，避免旧字段与新节点的列混排。
    placeholderData: (previous, previousQuery) =>
      previousQuery?.queryKey[4] === templateID && previousQuery.queryKey[5] === nodeID
        ? previous
        : undefined,
  });
  const statistics = useQuery({
    ...timelineViewStatisticsOptions(workspaceID, templateID, nodeID, filters),
    enabled: enabled && canStatistics,
    placeholderData: (previous, previousQuery) =>
      previousQuery?.queryKey[4] === templateID && previousQuery.queryKey[5] === nodeID
        ? previous
        : undefined,
  });
  return { query, statistics };
}

export function usePersonTimelineView({
  workspaceID,
  filters,
  active,
  canList,
  canStatistics,
}: {
  workspaceID: string;
  filters: PersonFilters;
  active: boolean;
  canList: boolean;
  canStatistics: boolean;
}) {
  const client = useQueryClient();
  const pagination = useTablePagination();
  const storageKey = `cpc-person:timeline-template:${workspaceID}`;
  const [storedTemplateID] = useState(() => {
    try {
      const id = Number(localStorage.getItem(storageKey));
      return Number.isSafeInteger(id) && id > 0 ? id : 0;
    } catch {
      return 0;
    }
  });
  const [keyword, setKeyword] = useState('');
  const [chosenTemplate, setChosenTemplate] = useState<{ value: string; label: string } | null>(
    null,
  );
  const [selection, setSelection] = useState({ nodeID: 0, pendingNodeID: 0, secondActive: false });
  const { nodeID, pendingNodeID, secondActive } = selection;
  const templates = useQuery({
    ...personTimelineTemplateOptions(workspaceID, 'list', keyword),
    enabled: active && canList,
  });
  const defaultTemplate = client.getQueryData(
    personTimelineTemplateOptions(workspaceID, 'list', '').queryKey,
  )?.[0];
  // 只恢复当前人员权限范围内仍可见的模板。
  const listedTemplate =
    chosenTemplate ??
    templates.data?.find((option) => option.value === String(storedTemplateID)) ??
    templates.data?.[0];
  // 未搜索的目录超过数量限制时，由模板详情验证已保存的选择。
  const canRestoreByID =
    keyword === '' && templates.error instanceof ApiError && templates.error.status === 400;
  const templateID = Number(listedTemplate?.value ?? (canRestoreByID ? storedTemplateID : 0));
  const accessible = canList && !denied(templates.error);
  const template = useQuery({
    ...timelineViewOptions(workspaceID, templateID),
    enabled: active && accessible && templateID > 0,
  });
  const templateData = accessible && !denied(template.error) ? template.data : undefined;
  const selectedTemplate =
    listedTemplate ??
    (templateData ? { value: String(templateID), label: templateData.template_name } : undefined);
  const nodes = templateData?.nodes ?? [];
  const node = nodes.find((item) => item.numeric_id === nodeID) ?? nodes[0];
  const selectedID = node?.numeric_id ?? 0;
  const ready = accessible && templateID > 0 && selectedID > 0;
  const switchingNode =
    active &&
    ready &&
    pendingNodeID !== selectedID &&
    nodes.some((item) => item.numeric_id === pendingNodeID);
  const resultOptions = {
    workspaceID,
    templateID,
    filters,
    pageSize: pagination.pageSize,
    canStatistics,
  };
  const current = {
    ...resultOptions,
    nodeID: selectedID,
    page: pagination.page,
    enabled: active && ready,
  };
  const target = { ...resultOptions, nodeID: pendingNodeID, page: 1, enabled: switchingNode };
  // 交换两组查询的用途，让目标结果成为当前结果时沿用原查询，避免再次请求。
  const first = useTimelineNodeResults(secondActive ? target : current);
  const second = useTimelineNodeResults(secondActive ? current : target);
  const { query, statistics } = secondActive ? second : first;
  const { query: nextList, statistics: nextStatistics } = secondActive ? first : second;
  // 切换前保留当前节点的统计、列和列表，目标结果就绪后一起更新。
  if (
    switchingNode &&
    (denied(nextList.error) ||
      (canStatistics && denied(nextStatistics.error)) ||
      (!nextList.isPending &&
        !nextList.isPlaceholderData &&
        (!canStatistics || (!nextStatistics.isPending && !nextStatistics.isPlaceholderData))))
  ) {
    setSelection({ nodeID: pendingNodeID, pendingNodeID: 0, secondActive: !secondActive });
    pagination.setPage(1);
  }
  const data = ready && !denied(query.error) ? query.data : undefined;
  const stats = ready && canStatistics && !denied(statistics.error) ? statistics.data : undefined;
  const options = [...(denied(templates.error) ? [] : (templates.data ?? []))];
  if (
    selectedTemplate &&
    accessible &&
    !options.some((item) => item.value === selectedTemplate.value)
  ) {
    options.unshift(selectedTemplate);
  }

  return {
    templates,
    template,
    templateID,
    node,
    nodes,
    pendingNodeID: switchingNode ? pendingNodeID : 0,
    query,
    statistics,
    data,
    stats,
    pagination,
    canStatistics,
    options,
    loading:
      active &&
      canList &&
      (templates.isPending ||
        (templateID > 0 && template.isPending) ||
        (ready && (query.isPending || (canStatistics && statistics.isPending)))),
    searchTemplates: (value: string) => {
      // 搜索选项时保留当前选择，防止搜索结果改变默认模板。
      if (selectedTemplate) setChosenTemplate(selectedTemplate);
      setKeyword(value);
    },
    selectTemplate: (value: string) => {
      const option =
        options.find((item) => item.value === value) ??
        (defaultTemplate?.value === value ? defaultTemplate : undefined);
      if (!option) return;
      try {
        localStorage.setItem(storageKey, value);
      } catch {
        // 本地存储不可写时仍允许在当前页面切换模板。
      }
      setChosenTemplate(option);
      if (value === String(templateID)) return;
      setSelection({ nodeID: 0, pendingNodeID: 0, secondActive });
      pagination.setPage(1);
    },
    selectNode: (value: number) => {
      setSelection({ ...selection, pendingNodeID: value === selectedID ? 0 : value });
    },
    fetchPage: (page: number, size: number, values = filters) =>
      ready
        ? client.query({
            ...timelineViewListOptions(workspaceID, templateID, selectedID, values, page, size),
            staleTime: 0,
          })
        : Promise.resolve(),
    fetchStatistics: (values: PersonFilters) =>
      ready && canStatistics
        ? client.query({
            ...timelineViewStatisticsOptions(workspaceID, templateID, selectedID, values),
            staleTime: 0,
          })
        : Promise.resolve(),
  };
}
