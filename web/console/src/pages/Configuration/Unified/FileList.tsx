import React from 'react';
import { Button, Dialog, DialogActions, DialogBody, DialogContent, DialogSurface, DialogTitle, Field, Input, Select, Textarea } from '@fluentui/react-components';
import { useNavigate } from 'components/Router';
import { ConfigFileSummary, ConfigGroup, listAllConfigGroups, listConfigFiles, saveConfigFileTemplate } from 'services/unified_config';
import { fileFormat } from './ContentEditor';
import style from './workspace.module.less';

export default function FileList({ environments, initialEnvironment = '', initialGroup = '', onOpen }: {
  environments: string[]; initialEnvironment?: string; initialGroup?: string;
  onOpen: (environment: string, group: string, name: string) => void;
}) {
  const navigate = useNavigate();
  const [environment, setEnvironment] = React.useState(initialEnvironment);
  const [group, setGroup] = React.useState(initialGroup);
  const [query, setQuery] = React.useState('');
  const [items, setItems] = React.useState<ConfigFileSummary[]>([]);
  const [tokens, setTokens] = React.useState(['']); const [page, setPage] = React.useState(0);
  const [next, setNext] = React.useState(''); const [error, setError] = React.useState(''); const [loading, setLoading] = React.useState(false);
  const [create, setCreate] = React.useState(false); const [createGroup, setCreateGroup] = React.useState('');
  const [groups, setGroups] = React.useState<ConfigGroup[]>([]); const [groupsLoading, setGroupsLoading] = React.useState(false);
  const [name, setName] = React.useState(''); const [description, setDescription] = React.useState('');
  const [busy, setBusy] = React.useState(false); const [createError, setCreateError] = React.useState('');
  const selectedGroup = groups.find(item => item.name === createGroup);

  React.useEffect(() => { setEnvironment(initialEnvironment); setGroup(initialGroup); setTokens(['']); setPage(0); }, [initialEnvironment, initialGroup]);
  React.useEffect(() => { if (environments.length && !environments.includes(environment)) setEnvironment(environments[0]); }, [environment, environments]);
  React.useEffect(() => {
    if (!environment) return;
    let active = true; setError(''); setLoading(true);
    listConfigFiles(environment, group, query, tokens[page]).then(data => {
      if (active) { setItems(data.items || []); setNext(data.nextPageToken || ''); }
    }).catch(e => { if (active) { setItems([]); setNext(''); setError(e instanceof Error ? e.message : String(e)); } })
      .finally(() => { if (active) setLoading(false); });
    return () => { active = false; };
  }, [environment, group, query, page, tokens]);
  React.useEffect(() => {
    if (!create || !environment) return;
    let active = true; setGroups([]); setCreateGroup(''); setGroupsLoading(true); setCreateError('');
    listAllConfigGroups(environment).then(data => {
      if (!active) return;
      setGroups(data);
      setCreateGroup(data.some(item => item.name === group) ? group : data.some(item => item.name === 'DEFAULT_GROUP') ? 'DEFAULT_GROUP' : '');
    }).catch(e => { if (active) setCreateError(`加载分组失败：${e instanceof Error ? e.message : String(e)}`); })
      .finally(() => { if (active) setGroupsLoading(false); });
    return () => { active = false; };
  }, [create, environment, group]);

  const openCreate = () => { setName(''); setDescription(''); setCreateError(''); setCreate(true); };
  const createFile = async () => {
    if (!name.trim() || !selectedGroup) { setCreateError('请选择分组并填写文件名'); return; }
    setBusy(true); setCreateError('');
    try {
      const key = { group: selectedGroup.name, name: name.trim() };
      const definition = { content: '', engine: 'literal' as const, format: fileFormat(name), parameters: [], conditionGroups: [], parameterBindings: [] };
      await saveConfigFileTemplate({ key, definition, environments: selectedGroup.environments, revision: '0', description }, '0', selectedGroup.revision);
      onOpen(environment, key.group, key.name);
    } catch (e) { setCreateError(`创建失败：${e instanceof Error ? e.message : String(e)}`); }
    finally { setBusy(false); }
  };
  const manageGroups = () => navigate(`/configuration/groups?${new URLSearchParams({ environment })}`);

  return <section><h2>配置文件</h2><div className={style.listToolbar}>
    <Field label="环境"><Select value={environment} onChange={e => { setEnvironment(e.target.value); setTokens(['']); setPage(0); }}>{environments.map(e => <option key={e}>{e}</option>)}</Select></Field>
    <Field label="分组"><Input value={group} onChange={(_, data) => { setGroup(data.value); setTokens(['']); setPage(0); }} /></Field>
    <Field label="搜索"><Input value={query} onChange={(_, data) => { setQuery(data.value); setTokens(['']); setPage(0); }} /></Field>
    <Button appearance="primary" disabled={!environment} onClick={openCreate}>新建配置</Button>
    <Button onClick={manageGroups}>管理配置分组</Button>
  </div>
    {error && <p role="alert">{error}</p>}{loading ? <p role="status">正在加载配置文件…</p> : <><table><thead><tr><th>文件名</th><th>分组</th><th>描述</th><th>状态</th></tr></thead><tbody>{items.map(item => <tr key={`${item.key.group}/${item.key.name}`}><td><button onClick={() => onOpen(environment, item.key.group, item.key.name)}>{item.key.name}</button></td><td>{item.key.group}</td><td>{item.description}</td><td>{item.offline ? '已下线' : item.hasActiveRelease ? '已发布' : item.hasDraft ? '草稿' : item.hasSharedTemplate ? '待保存草稿' : '未创建'}</td></tr>)}</tbody></table>{!items.length && !error && <p className={style.empty}>{environment ? '当前环境没有符合条件的配置文件。' : '请先创建业务环境。'}</p>}<Button appearance="outline" disabled={!page} onClick={() => setPage(page - 1)}>上一页</Button><Button appearance="outline" disabled={!next} onClick={() => { setTokens([...tokens.slice(0, page + 1), next]); setPage(page + 1); }}>下一页</Button></>}
    <Dialog open={create} onOpenChange={(_, data) => { if (!busy) setCreate(data.open); }}><DialogSurface className={style.dialog}><DialogBody><DialogTitle>新建配置文件</DialogTitle><DialogContent className={style.createForm}>
      <Field label="配置分组" required hint="仅显示当前环境可用的分组。"><Select disabled={busy || groupsLoading} value={createGroup} onChange={e => setCreateGroup(e.target.value)}><option value="">请选择配置分组</option>{groups.map(item => <option key={item.name} value={item.name}>{item.name}</option>)}</Select></Field>
      {groupsLoading && <p role="status">正在加载配置分组…</p>}
      {!groupsLoading && !groups.length && !createError && <p>当前环境尚无配置分组，请先<Button appearance="subtle" onClick={manageGroups}>管理配置分组</Button>。</p>}
      {selectedGroup && <p>继承分组环境：{selectedGroup.environments.join('、')}</p>}
      <Field label="文件名" required><Input disabled={busy} value={name} onChange={(_, data) => setName(data.value)} /></Field>
      <Field label="描述"><Textarea disabled={busy} value={description} onChange={(_, data) => setDescription(data.value)} /></Field>
      {createError && <p role="alert" className={style.error}>{createError}</p>}
    </DialogContent><DialogActions><Button disabled={busy} onClick={() => setCreate(false)}>关闭</Button><Button appearance="primary" disabled={busy || groupsLoading || !selectedGroup} onClick={() => void createFile()}>创建</Button></DialogActions></DialogBody></DialogSurface></Dialog>
  </section>;
}
