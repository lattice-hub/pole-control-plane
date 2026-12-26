import React from 'react';
import { Button, Checkbox, Dialog, DialogActions, DialogBody, DialogContent, DialogSurface, DialogTitle, Field, Input, Textarea } from '@fluentui/react-components';
import { Button as ToolbarButton, Table, Tooltip } from 'components/Fluent';
import { AddIcon, RefreshIcon } from 'components/Fluent/icons';
import { OperationButton, OperationButtonGroup } from 'components/OperationButton';
import QueryComposer from 'components/QueryComposer';
import ResourceNameLink from 'components/ResourceNameLink';
import { useNavigate, useSearchParams } from 'components/Router';
import { ConfigGroup, deleteConfigGroup, listAllConfigGroups, saveConfigGroup } from 'services/unified_config';
import { ConfigListLayout, EnvironmentSelect, configOperationColumns, useConfigEnvironments } from '../ListLayout';
import style from '../Unified/workspace.module.less';

const message = (error: unknown) => error instanceof Error ? error.message : String(error);

type GroupListResult = { environment: string; refresh: number } & (
  { status: 'success'; items: ConfigGroup[] } | { status: 'error'; error: string }
);

export default function ConfigGroups() {
  const navigate = useNavigate();
  const [params] = useSearchParams();
  const { environments, loading: environmentsLoading, error: environmentError, retry: retryEnvironments } = useConfigEnvironments();
  const requestedEnvironment = params.get('environment') || '';
  const environment = requestedEnvironment || environments[0] || '';
  const environmentsReady = !environmentsLoading && !environmentError;
  const canLoadGroups = environmentsReady && environments.includes(environment);
  const invalidEnvironment = environmentsReady && Boolean(requestedEnvironment) && !canLoadGroups;
  const [result, setResult] = React.useState<GroupListResult>();
  const [keyword, setKeyword] = React.useState('');
  const [pagination, setPagination] = React.useState({ environment: '', current: 1, pageSize: 10 });
  const [refresh, setRefresh] = React.useState(0);
  const [editor, setEditor] = React.useState<'create' | 'edit'>();
  const [original, setOriginal] = React.useState<ConfigGroup>();
  const [name, setName] = React.useState(''); const [description, setDescription] = React.useState(''); const [selected, setSelected] = React.useState<string[]>([]);
  const [deleting, setDeleting] = React.useState<{ group: ConfigGroup; environment: string }>();
  const [busy, setBusy] = React.useState(false); const [actionError, setActionError] = React.useState(''); const [notice, setNotice] = React.useState('');

  React.useEffect(() => {
    if (!canLoadGroups) return;
    let active = true;
    listAllConfigGroups(environment).then(items => {
      if (active) setResult({ environment, refresh, status: 'success', items });
    }).catch(reason => {
      if (active) setResult({ environment, refresh, status: 'error', error: `加载配置分组失败：${message(reason)}` });
    });
    return () => { active = false; };
  }, [canLoadGroups, environment, refresh]);

  const currentResult = canLoadGroups && result?.environment === environment && result.refresh === refresh ? result : undefined;
  const hasLoaded = currentResult?.status === 'success';
  const items = hasLoaded ? currentResult.items : [];
  const groupsError = currentResult?.status === 'error' ? currentResult.error : '';
  const loading = environmentsLoading || (canLoadGroups && !currentResult);
  const loadError = environmentError || groupsError;
  const feedbackError = loadError || (invalidEnvironment ? `环境 ${requestedEnvironment} 不可用，请选择可用的业务环境。` : '');
  const query = keyword.trim().toLocaleLowerCase();
  const filteredItems = query
    ? items.filter(item => item.name.toLocaleLowerCase().includes(query) || item.description?.toLocaleLowerCase().includes(query))
    : items;
  const pageSize = pagination.pageSize;
  const currentPage = pagination.environment === environment
    ? Math.min(pagination.current, Math.max(1, Math.ceil(filteredItems.length / pageSize)))
    : 1;
  const start = (currentPage - 1) * pageSize;

  const changeEnvironment = (value: string) => {
    if (value === environment) return;
    setResult(undefined);
    setPagination(current => ({ ...current, environment: value, current: 1 }));
    navigate(`/configuration/groups?${new URLSearchParams({ environment: value })}`, { replace: true });
  };
  const changeKeyword = (value: string) => {
    setKeyword(value);
    setPagination(current => ({ ...current, environment, current: 1 }));
  };
  const refreshGroups = () => {
    setPagination(current => ({ ...current, environment, current: currentPage }));
    setRefresh(value => value + 1);
  };

  const openEditor = (group?: ConfigGroup) => {
    setOriginal(group); setName(group?.name || ''); setDescription(group?.description || '');
    setSelected(group ? [...group.environments] : environment ? [environment] : []);
    setActionError(''); setEditor(group ? 'edit' : 'create');
  };
  const save = async () => {
    if (!name.trim() || !selected.length) { setActionError('请填写分组名称并选择至少一个环境'); return; }
    setBusy(true); setActionError('');
    try {
      await saveConfigGroup({ name: name.trim(), description, environments: selected, ...(original ? { revision: original.revision } : {}) }, original?.revision || '');
      const visibleEnvironment = selected.includes(environment) ? environment : selected.find(value => environments.includes(value));
      setEditor(undefined); setNotice(`配置分组 ${name.trim()} 已保存`);
      if (visibleEnvironment && visibleEnvironment !== environment) {
        changeEnvironment(visibleEnvironment);
      } else {
        setPagination(current => ({ ...current, environment, current: 1 }));
        setRefresh(value => value + 1);
      }
    } catch (reason) { setActionError(`保存失败：${message(reason)}`); }
    finally { setBusy(false); }
  };
  const remove = async () => {
    if (!deleting) return;
    setBusy(true); setActionError('');
    try {
      await deleteConfigGroup(deleting.group.name, deleting.group.revision, deleting.environment);
      setNotice(`配置分组 ${deleting.group.name} 已删除`); setDeleting(undefined); refreshGroups();
    } catch (reason) { setActionError(`删除失败：${message(reason)}`); }
    finally { setBusy(false); }
  };
  const choices = [...new Set([...environments, ...selected])];
  const columns = [
    {
      colKey: 'name',
      title: '分组名称',
      width: 208,
      cell: ({ row }: { row: ConfigGroup }) => (
        <ResourceNameLink name={row.name} onClick={() => navigate(`/configuration/files?${new URLSearchParams({ environment, group: row.name })}`)} />
      ),
    },
    { colKey: 'description', title: '描述', minWidth: 144 },
    {
      colKey: 'environments',
      title: '关联环境',
      width: 158,
      cell: ({ row }: { row: ConfigGroup }) => row.environments.join('、'),
    },
    ...configOperationColumns,
    {
      colKey: 'action',
      title: '操作',
      width: 104,
      cell: ({ row }: { row: ConfigGroup }) => (
        <OperationButtonGroup>
          <OperationButton action="edit" label="编辑配置分组" onClick={() => openEditor(row)} />
          <OperationButton action="delete" label="删除配置分组" onClick={() => {
            setDeleting({ group: row, environment });
            setActionError('');
          }} />
        </OperationButtonGroup>
      ),
    },
  ];
  let empty = query ? '没有匹配的配置分组。' : '当前环境尚无配置分组。';
  if (loadError) empty = '无法获取配置分组。';
  else if (invalidEnvironment) empty = '请选择业务环境。';
  else if (!environment) empty = '请先创建业务环境。';

  return <>
    <ConfigListLayout
      title="配置分组"
      heading="配置分组 → 配置文件 → 保存草稿 → 发布配置"
      description="点击分组名称管理配置文件。组内文件继承分组关联的环境，各环境独立保存草稿和发布。"
      action={<ToolbarButton variant="outline" onClick={() => navigate('/namespace')}>选择或创建环境</ToolbarButton>}
      metrics={[
        { label: '配置分组', value: hasLoaded ? items.length : '—' },
        { label: '单环境分组', value: hasLoaded ? items.filter(item => item.environments.length === 1).length : '—' },
        { label: '跨环境分组', value: hasLoaded ? items.filter(item => item.environments.length > 1).length : '—' },
      ]}
      toolbarTitle="配置分组清单"
      count={loading ? '正在同步列表' : loadError ? '加载失败' : canLoadGroups ? `共 ${filteredItems.length} 条` : '请选择环境'}
      filters={(
        <>
          <EnvironmentSelect
            value={environment}
            options={environments}
            disabled={!environmentsReady}
            onChange={value => { setNotice(''); changeEnvironment(value); }}
          />
          <QueryComposer
            keyword={keyword}
            keywordPlaceholder="搜索分组名称或描述"
            mode="instant"
            onKeywordChange={changeKeyword}
            onReset={() => changeKeyword('')}
            actions={(
              <>
                <Tooltip content="刷新配置分组">
                  <ToolbarButton
                    aria-label="刷新配置分组"
                    shape="square"
                    variant="outline"
                    disabled={loading || (!canLoadGroups && !environmentError)}
                    onClick={environmentError ? retryEnvironments : refreshGroups}
                  ><RefreshIcon /></ToolbarButton>
                </Tooltip>
                <ToolbarButton theme="primary" icon={<AddIcon />} disabled={!canLoadGroups} onClick={() => openEditor()}>新建配置分组</ToolbarButton>
              </>
            )}
          />
        </>
      )}
      feedback={(
        <>
          {feedbackError && <p role="alert">{feedbackError}</p>}
          {notice && <p role="status">{notice}</p>}
        </>
      )}
    >
      <Table
        aria-label="配置分组清单"
        data={filteredItems.slice(start, start + pageSize)}
        columns={columns}
        cellEmptyContent="—"
        rowKey="name"
        loading={loading}
        empty={empty}
        pagination={hasLoaded && {
          current: currentPage,
          pageSize,
          total: filteredItems.length,
          onChange: ({ current, pageSize }: { current: number; pageSize: number }) => {
            setPagination({ environment, current, pageSize });
          },
        }}
      />
    </ConfigListLayout>
    <Dialog open={!!editor} onOpenChange={(_, data) => { if (!data.open && !busy) setEditor(undefined); }}><DialogSurface className={style.dialog}><DialogBody><DialogTitle>{editor === 'create' ? '新建配置分组' : '编辑配置分组'}</DialogTitle><DialogContent className={style.createForm}>
      <Field label="分组名称" required hint={editor === 'edit' ? '分组名称用于配置身份，创建后不可更改。' : undefined}><Input disabled={busy} readOnly={editor === 'edit'} value={name} onChange={(_, data) => setName(data.value)} /></Field>
      <Field label="描述"><Textarea disabled={busy} value={description} onChange={(_, data) => setDescription(data.value)} /></Field>
      <fieldset disabled={busy}><legend>关联环境</legend>{choices.map(item => <Checkbox key={item} label={environments.includes(item) ? item : `${item}（当前不可选）`} disabled={!environments.includes(item)} checked={selected.includes(item)} onChange={(_, data) => setSelected(data.checked === true ? [...selected, item] : selected.filter(value => value !== item))} />)}</fieldset>
      <p>{editor === 'create' ? '已有同名配置文件会继承该分组的环境。' : '组内配置文件继承分组环境；已有草稿或发布历史的环境不能移除。'}环境变更不会自动发布配置。</p>
      {actionError && <p role="alert" className={style.error}>{actionError}</p>}
    </DialogContent><DialogActions><Button disabled={busy} onClick={() => setEditor(undefined)}>取消</Button><Button appearance="primary" disabled={busy} onClick={() => void save()}>保存</Button></DialogActions></DialogBody></DialogSurface></Dialog>
    <Dialog open={!!deleting} onOpenChange={(_, data) => { if (!data.open && !busy) setDeleting(undefined); }}><DialogSurface><DialogBody><DialogTitle>删除配置分组</DialogTitle><DialogContent><p>确认删除 {deleting?.group.name}？仅空分组可删除。</p>{actionError && <p role="alert" className={style.error}>{actionError}</p>}</DialogContent><DialogActions><Button disabled={busy} onClick={() => setDeleting(undefined)}>取消</Button><Button appearance="primary" disabled={busy} onClick={() => void remove()}>删除</Button></DialogActions></DialogBody></DialogSurface></Dialog>
  </>;
}
