import React from 'react';
import dayjs from 'dayjs';
import { Select } from '@fluentui/react-components';
import { ResourceHeader, ResourceToolbar } from 'components/ResourceLayout';
import { describeBusinessNamespaces } from 'services/namespace';
import type { ConfigOperation } from 'services/unified_config';
import style from './list.module.less';

const operationLabels: Record<string, string> = {
  group_created: '创建分组', group_updated: '编辑分组', template_created: '创建共享模板', template_updated: '更新共享模板',
  draft_saved: '保存草稿', published: '发布配置', rolled_back: '回滚版本', offline: '下线配置',
  gray_promoted: '灰度转正式', gray_stopped: '停止灰度', all_gray_stopped: '停止全部灰度', release_copied_to_draft: '复制版本到草稿',
};

type OperationCell = { row: { lastOperation?: ConfigOperation } };

export const configOperationColumns = [
  {
    colKey: 'actor', title: '操作人', width: 148,
    cell: ({ row: { lastOperation: op } }: OperationCell) => {
      if (!op?.actor) return '—';
      const name = op.actorName || op.actor.replace(/^Principal(User|Group)\//, '');
      const display = op.actor.startsWith('PrincipalGroup/') ? `用户组 · ${name}` : name;
      return <span className={style.actor} title={op.actorName ? `${display}（${op.actor}）` : op.actor}>{display}</span>;
    },
  },
  {
    colKey: 'operatedAt', title: '操作时间', width: 188,
    cell: ({ row: { lastOperation: op } }: OperationCell) => {
      if (!op?.at || !dayjs(op.at).isValid()) return '—';
      const action = operationLabels[op.kind] || '最近操作';
      return <time className={style.operationTime} dateTime={op.at} title={`${action} · ${op.at}`}>{dayjs(op.at).format('YYYY-MM-DD HH:mm:ss')}</time>;
    },
  },
];

export function useConfigEnvironments() {
  const [environments, setEnvironments] = React.useState<string[]>([]);
  const [loading, setLoading] = React.useState(true);
  const [error, setError] = React.useState('');
  const [attempt, setAttempt] = React.useState(0);

  React.useEffect(() => {
    let active = true;
    setLoading(true);
    setError('');
    describeBusinessNamespaces().then(items => {
      if (active) setEnvironments(items.map(item => item.name));
    }).catch(reason => {
      if (active) setError(`加载环境失败：${reason instanceof Error ? reason.message : String(reason)}`);
    }).finally(() => {
      if (active) setLoading(false);
    });
    return () => { active = false; };
  }, [attempt]);

  return { environments, loading, error, retry: () => setAttempt(value => value + 1) };
}

export function EnvironmentSelect({ value, options, onChange, disabled }: {
  value: string; options: string[]; onChange: (value: string) => void; disabled?: boolean;
}) {
  return (
    <label className={style.environment}>
      环境
      <Select aria-label="环境" disabled={disabled || !options.length} value={value} onChange={event => onChange(event.target.value)}>
        {!options.includes(value) && <option value={value} disabled>{value || '请选择环境'}</option>}
        {options.map(option => <option key={option} value={option}>{option}</option>)}
      </Select>
    </label>
  );
}

interface ListLayoutProps {
  title: string;
  heading: React.ReactNode;
  description: React.ReactNode;
  action?: React.ReactNode;
  metrics: Array<{ label: string; value: React.ReactNode }>;
  toolbarTitle: string;
  count: string;
  filters: React.ReactNode;
  feedback?: React.ReactNode;
  children: React.ReactNode;
}

export function ConfigListLayout({
  title, heading, description, action, metrics, toolbarTitle, count, filters, feedback, children,
}: ListLayoutProps) {
  return (
    <main className={style.page}>
      <ResourceHeader eyebrow="配置中心" title={title} density="compact" placement="app-header" />
      <section className={style.onboarding}>
        <div className={style.context}><strong>{heading}</strong><p>{description}</p></div>
        {action}
      </section>
      <section className={style.metricRail} aria-label={`${title}概览`}>
        {metrics.map(({ label, value }) => (
          <div className={style.metricItem} key={label}><span>{label}</span><strong>{value}</strong></div>
        ))}
      </section>
      <ResourceToolbar density="compact" title={toolbarTitle} count={count} filters={filters} />
      {feedback}
      <section className={`${style.tableSurface} ${style.serviceTableSurface}`} aria-label={toolbarTitle}>
        {children}
      </section>
    </main>
  );
}
