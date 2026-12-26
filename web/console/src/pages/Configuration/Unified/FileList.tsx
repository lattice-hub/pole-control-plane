import React from 'react';
import {
  Badge, Dialog, DialogActions, DialogBody, DialogContent, DialogSurface, DialogTitle, Field, Input, Select, Textarea,
} from '@fluentui/react-components';
import { ArrowLeft20Regular } from '@fluentui/react-icons';
import { Button, Table, Tooltip } from 'components/Fluent';
import { AddIcon, RefreshIcon } from 'components/Fluent/icons';
import { OperationButton, OperationButtonGroup } from 'components/OperationButton';
import QueryComposer from 'components/QueryComposer';
import ResourceNameLink from 'components/ResourceNameLink';
import { useNavigate } from 'components/Router';
import { ConfigFileSummary, ConfigGroup, listAllConfigGroups, listConfigFiles, saveConfigFileTemplate } from 'services/unified_config';
import { ConfigListLayout, EnvironmentSelect, configOperationColumns, useConfigEnvironments } from '../ListLayout';
import layout from '../list.module.less';
import { fileFormat } from './ContentEditor';
import style from './workspace.module.less';

const message = (error: unknown) => error instanceof Error ? error.message : String(error);

function fileStatus(file: ConfigFileSummary) {
  if (file.offline) return <Badge appearance="tint" color="subtle">已下线</Badge>;
  if (file.hasActiveRelease) return <Badge appearance="tint" color="success">已发布</Badge>;
  if (file.hasDraft) return <Badge appearance="tint" color="brand">草稿</Badge>;
  return <Badge appearance="tint" color="informative">{file.hasSharedTemplate ? '待保存草稿' : '未创建'}</Badge>;
}

export default function FileList({ initialEnvironment, group }: { initialEnvironment: string; group: string }) {
  const navigate = useNavigate();
  const scope = useConfigEnvironments();
  const environment = initialEnvironment || scope.environments[0] || '';
  const validEnvironment = scope.environments.includes(environment);
  const [groups, setGroups] = React.useState<ConfigGroup[]>([]);
  const [groupError, setGroupError] = React.useState('');
  const [groupsLoading, setGroupsLoading] = React.useState(true);
  const [query, setQuery] = React.useState('');
  const [pageSize, setPageSize] = React.useState(10);
  const [tokens, setTokens] = React.useState(['']);
  const page = tokens.length - 1;
  const [items, setItems] = React.useState<ConfigFileSummary[]>([]);
  const [next, setNext] = React.useState('');
  const [error, setError] = React.useState('');
  const [loading, setLoading] = React.useState(true);
  const [refresh, setRefresh] = React.useState(0);
  const [create, setCreate] = React.useState(false);
  const [createGroup, setCreateGroup] = React.useState('');
  const [name, setName] = React.useState('');
  const [description, setDescription] = React.useState('');
  const [busy, setBusy] = React.useState(false);
  const [createError, setCreateError] = React.useState('');
  const currentGroup = groups.find(item => item.name === group);
  const selectedGroup = group ? currentGroup : groups.find(item => item.name === createGroup);
  const environments = currentGroup
    ? scope.environments.filter(item => currentGroup.environments.includes(item))
    : scope.environments;

  React.useEffect(() => {
    if (!validEnvironment) return;
    let active = true;
    setGroupsLoading(true);
    setGroupError('');
    listAllConfigGroups(environment).then(data => {
      if (active) setGroups(data);
    }).catch(reason => {
      if (!active) return;
      setGroups([]);
      setGroupError(`加载分组失败：${message(reason)}`);
    }).finally(() => { if (active) setGroupsLoading(false); });
    return () => { active = false; };
  }, [validEnvironment, environment, refresh]);

  React.useEffect(() => {
    if (!validEnvironment) return;
    let active = true;
    setLoading(true);
    setError('');
    listConfigFiles(environment, group, query, tokens[page], pageSize).then(data => {
      if (!active) return;
      if (data.nextPageToken && tokens.includes(data.nextPageToken)) throw new Error('分页游标重复，请刷新重试');
      setItems(data.items || []);
      setNext(data.nextPageToken || '');
    }).catch(reason => {
      if (!active) return;
      setItems([]);
      setNext('');
      setError(`加载配置文件失败：${message(reason)}`);
    }).finally(() => { if (active) setLoading(false); });
    return () => { active = false; };
  }, [validEnvironment, environment, group, query, tokens, page, pageSize, refresh]);

  const back = () => navigate(`/configuration/groups?${new URLSearchParams({ environment })}`);
  const openFile = (fileGroup: string, fileName: string, tab?: 'history') => {
    const params = new URLSearchParams({ environment, group: fileGroup, name: fileName });
    if (tab) params.set('tab', tab);
    navigate(`/configuration/files?${params}`);
  };
  const runSearch = (value: string) => {
    setQuery(value.trim());
    setTokens(['']);
  };
  const openCreate = () => {
    setCreateGroup(group || (groups.some(item => item.name === 'DEFAULT_GROUP') ? 'DEFAULT_GROUP' : ''));
    setName('');
    setDescription('');
    setCreateError('');
    setCreate(true);
  };
  const createFile = async () => {
    if (!name.trim() || !selectedGroup) { setCreateError('请选择分组并填写文件名'); return; }
    setBusy(true);
    setCreateError('');
    try {
      const key = { group: selectedGroup.name, name: name.trim() };
      const definition = { content: '', engine: 'literal' as const, format: fileFormat(key.name), parameters: [], conditionGroups: [], parameterBindings: [] };
      await saveConfigFileTemplate({ key, definition, environments: selectedGroup.environments, revision: '0', description }, '0', selectedGroup.revision);
      openFile(key.group, key.name);
    } catch (reason) { setCreateError(`创建失败：${message(reason)}`); }
    finally { setBusy(false); }
  };

  const pending = scope.loading || (validEnvironment && loading);
  const failed = scope.error || error;
  const ready = validEnvironment && !pending && !failed;
  const partial = page > 0 || Boolean(next);
  const prefix = partial ? '本页' : '';
  const count = ready ? `${prefix || '共'} ${items.length} 条` : pending ? '加载中' : failed ? '加载失败' : '';
  const noGroup = validEnvironment && !groupsLoading && !groupError && (group ? !currentGroup : !groups.length);
  const empty = failed ? '无法获取配置文件，请刷新重试。'
    : !validEnvironment ? (environment ? '当前环境不可用，请重新选择业务环境。' : '请先创建业务环境。')
    : query ? '未找到匹配的配置文件，请调整搜索条件。'
    : page ? '本页没有配置文件，请返回上一页。'
    : noGroup ? '请返回配置分组，选择可用的分组。' : '暂无配置文件，点击“新建配置文件”开始配置。';
  const columns = [
    { colKey: 'name', title: '文件名', width: 208, cell: ({ row }: { row: ConfigFileSummary }) => (
      <ResourceNameLink name={row.key.name} onClick={() => openFile(row.key.group, row.key.name)} />
    ) },
    ...(!group ? [{ colKey: 'group', title: '分组', width: 128, cell: ({ row }: { row: ConfigFileSummary }) => row.key.group }] : []),
    { colKey: 'description', title: '描述', minWidth: 144, cell: ({ row }: { row: ConfigFileSummary }) => <span className={layout.description}>{row.description || '—'}</span> },
    { colKey: 'status', title: '状态', width: 158, cell: ({ row }: { row: ConfigFileSummary }) => fileStatus(row) },
    ...configOperationColumns,
    {
      colKey: 'action', title: '操作', width: 104,
      cell: ({ row }: { row: ConfigFileSummary }) => (
        <OperationButtonGroup>
          <OperationButton action="edit" label="编辑配置文件" onClick={() => openFile(row.key.group, row.key.name)} />
          <OperationButton action="history" onClick={() => openFile(row.key.group, row.key.name, 'history')} />
        </OperationButtonGroup>
      ),
    },
  ];

  return (
    <>
      <ConfigListLayout
        title="配置文件"
        heading={group ? `配置分组 · ${group}` : '全部配置文件'}
        description="配置文件继承分组的关联环境。各环境独立保存草稿，发布后才会生效。"
        action={<Button variant="outline" icon={<ArrowLeft20Regular />} onClick={back}>返回配置分组</Button>}
        metrics={[
          { label: `${prefix}配置文件`, value: ready ? items.length : '—' },
          { label: `${prefix}已发布`, value: ready ? items.filter(item => item.hasActiveRelease && !item.offline).length : '—' },
          { label: `${prefix}有草稿`, value: ready ? items.filter(item => item.hasDraft).length : '—' },
        ]}
        toolbarTitle="配置文件清单"
        count={count}
        filters={(
          <>
            <EnvironmentSelect value={environment} options={environments} disabled={scope.loading || Boolean(group && validEnvironment && groupsLoading)}
              onChange={value => navigate(`/configuration/files?${new URLSearchParams({ environment: value, group })}`, { replace: true })} />
            <QueryComposer
              keyword={query}
              keywordPlaceholder="搜索文件名或分组名"
              suggestions={items.map(item => item.key.name)}
              onKeywordChange={setQuery}
              onSubmit={({ keyword }) => runSearch(keyword)}
              onReset={() => runSearch('')}
              loading={pending}
              actions={(
                <>
                  <Tooltip content="刷新配置文件">
                    <Button aria-label="刷新配置文件" shape="square" variant="outline" onClick={() => {
                      if (!validEnvironment) scope.retry();
                      else setRefresh(value => value + 1);
                    }}><RefreshIcon /></Button>
                  </Tooltip>
                  <Button theme="primary" icon={<AddIcon />} disabled={!validEnvironment || groupsLoading || !!groupError || noGroup} onClick={openCreate}>
                    新建配置文件
                  </Button>
                </>
              )}
            />
          </>
        )}
        feedback={failed || groupError ? <p role="alert" className={layout.feedback}>{failed || groupError}</p>
          : noGroup && items.length > 0 ? <p role="status">当前环境没有可用于新建文件的分组，请返回配置分组检查关联环境。</p> : null}
      >
        <Table
          aria-label="配置文件清单"
          data={ready ? items : []}
          rowKey={(row: ConfigFileSummary) => JSON.stringify([row.key.group, row.key.name])}
          columns={columns}
          loading={pending}
          empty={empty}
          pagination={validEnvironment && {
            current: page + 1,
            pageSize,
            cursor: { hasNext: ready && Boolean(next), label: ready ? `${count}数据` : '' },
            onChange: ({ current, pageSize: size }: { current: number; pageSize: number }) => {
              if (size !== pageSize) {
                setPageSize(size);
                setTokens(['']);
              } else if (current <= page) {
                setTokens(tokens.slice(0, current));
              } else if (current === page + 2 && next) {
                setTokens([...tokens, next]);
              }
            },
          }}
        />
      </ConfigListLayout>
      <Dialog open={create} onOpenChange={(_, data) => { if (!busy) setCreate(data.open); }}>
        <DialogSurface className={style.dialog}>
          <DialogBody>
            <DialogTitle>新建配置文件</DialogTitle>
            <DialogContent className={style.createForm}>
              {group ? <div>配置分组　{group}</div> : (
                <Field label="配置分组" required>
                  <Select disabled={busy} value={createGroup} onChange={event => setCreateGroup(event.target.value)}>
                    <option value="">请选择配置分组</option>
                    {groups.map(item => <option key={item.name} value={item.name}>{item.name}</option>)}
                  </Select>
                </Field>
              )}
              {selectedGroup && <div>继承分组环境　{selectedGroup.environments.join('、')}</div>}
              <Field label="文件名" required><Input disabled={busy} value={name} onChange={(_, data) => setName(data.value)} /></Field>
              <Field label="描述"><Textarea disabled={busy} value={description} onChange={(_, data) => setDescription(data.value)} /></Field>
              {createError && <p role="alert" className={style.error}>{createError}</p>}
            </DialogContent>
            <DialogActions>
              <Button variant="outline" disabled={busy} onClick={() => setCreate(false)}>取消</Button>
              <Button theme="primary" loading={busy} disabled={!selectedGroup} onClick={() => void createFile()}>创建</Button>
            </DialogActions>
          </DialogBody>
        </DialogSurface>
      </Dialog>
    </>
  );
}
