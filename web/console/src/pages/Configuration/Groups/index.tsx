import React from 'react';
import { Button, Checkbox, Dialog, DialogActions, DialogBody, DialogContent, DialogSurface, DialogTitle, Field, Input, Select, Textarea } from '@fluentui/react-components';
import { useNavigate, useSearchParams } from 'components/Router';
import { ResourceHeader } from 'components/ResourceLayout';
import { describeBusinessNamespaces } from 'services/namespace';
import { ConfigGroup, deleteConfigGroup, listConfigGroups, saveConfigGroup } from 'services/unified_config';
import style from '../Unified/workspace.module.less';

const message = (error: unknown) => error instanceof Error ? error.message : String(error);

export default function ConfigGroups() {
  const navigate = useNavigate(); const [params] = useSearchParams();
  const [environments, setEnvironments] = React.useState<string[]>([]);
  const [environment, setEnvironment] = React.useState(params.get('environment') || '');
  const [environmentError, setEnvironmentError] = React.useState('');
  const [items, setItems] = React.useState<ConfigGroup[]>([]);
  const [tokens, setTokens] = React.useState(['']); const [page, setPage] = React.useState(0); const [next, setNext] = React.useState('');
  const [loading, setLoading] = React.useState(false); const [error, setError] = React.useState(''); const [refresh, setRefresh] = React.useState(0);
  const [editor, setEditor] = React.useState<'create' | 'edit'>();
  const [original, setOriginal] = React.useState<ConfigGroup>();
  const [name, setName] = React.useState(''); const [description, setDescription] = React.useState(''); const [selected, setSelected] = React.useState<string[]>([]);
  const [deleting, setDeleting] = React.useState<{ group: ConfigGroup; environment: string }>();
  const [busy, setBusy] = React.useState(false); const [actionError, setActionError] = React.useState(''); const [notice, setNotice] = React.useState('');

  React.useEffect(() => {
    let active = true;
    describeBusinessNamespaces().then(result => { if (active) setEnvironments(result.map(item => item.name)); })
      .catch(reason => { if (active) setEnvironmentError(`加载环境失败：${message(reason)}`); });
    return () => { active = false; };
  }, []);
  React.useEffect(() => { if (environments.length && !environments.includes(environment)) setEnvironment(environments[0]); }, [environment, environments]);
  React.useEffect(() => {
    if (!environment) return;
    let active = true; setError(''); setLoading(true);
    listConfigGroups(environment, tokens[page]).then(result => {
      if (active) { setItems(result.items || []); setNext(result.nextAfter || ''); }
    }).catch(reason => { if (active) { setItems([]); setNext(''); setError(`加载配置分组失败：${message(reason)}`); } })
      .finally(() => { if (active) setLoading(false); });
    return () => { active = false; };
  }, [environment, page, tokens, refresh]);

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
      setEditor(undefined); setNotice(`配置分组 ${name.trim()} 已保存`); setTokens(['']); setPage(0);
      if (visibleEnvironment && visibleEnvironment !== environment) setEnvironment(visibleEnvironment);
      else setRefresh(value => value + 1);
    } catch (reason) { setActionError(`保存失败：${message(reason)}`); }
    finally { setBusy(false); }
  };
  const remove = async () => {
    if (!deleting) return;
    setBusy(true); setActionError('');
    try {
      await deleteConfigGroup(deleting.group.name, deleting.group.revision, deleting.environment);
      setNotice(`配置分组 ${deleting.group.name} 已删除`); setDeleting(undefined); setRefresh(value => value + 1);
    } catch (reason) { setActionError(`删除失败：${message(reason)}`); }
    finally { setBusy(false); }
  };
  const choices = [...new Set([...environments, ...selected])];

  return <main className={style.page}><ResourceHeader eyebrow="配置中心" title="配置分组" density="compact" placement="app-header" />
    <section><p className={style.muted}>配置文件继承所属分组的环境，各环境仍独立保存草稿和发布。</p>
      <div className={style.listToolbar}><Field label="环境"><Select value={environment} onChange={event => { setEnvironment(event.target.value); setTokens(['']); setPage(0); setNotice(''); }}>{environments.map(item => <option key={item}>{item}</option>)}</Select></Field>
        <Button appearance="primary" disabled={!environments.length} onClick={() => openEditor()}>新建配置分组</Button>
      </div>
      {environmentError && <p role="alert">{environmentError}</p>}{error && <p role="alert">{error}</p>}{notice && <p role="status">{notice}</p>}
      {loading ? <p role="status">正在加载配置分组…</p> : <><table><thead><tr><th>分组名称</th><th>描述</th><th>关联环境</th><th>操作</th></tr></thead><tbody>{items.map(item => <tr key={item.name}>
        <td><button onClick={() => navigate(`/configuration/files?${new URLSearchParams({ environment, group: item.name })}`)}>{item.name}</button></td>
        <td>{item.description}</td><td>{item.environments.join('、')}</td><td><Button appearance="subtle" onClick={() => openEditor(item)}>编辑</Button><Button appearance="subtle" onClick={() => { setDeleting({ group: item, environment }); setActionError(''); }}>删除</Button></td>
      </tr>)}</tbody></table>{!items.length && !error && !environmentError && <p className={style.empty}>{environment ? '当前环境尚无配置分组。' : '请先创建业务环境。'}</p>}
        <Button appearance="outline" disabled={!page} onClick={() => setPage(page - 1)}>上一页</Button><Button appearance="outline" disabled={!next} onClick={() => { setTokens([...tokens.slice(0, page + 1), next]); setPage(page + 1); }}>下一页</Button>
      </>}
    </section>
    <Dialog open={!!editor} onOpenChange={(_, data) => { if (!data.open && !busy) setEditor(undefined); }}><DialogSurface className={style.dialog}><DialogBody><DialogTitle>{editor === 'create' ? '新建配置分组' : '编辑配置分组'}</DialogTitle><DialogContent className={style.createForm}>
      <Field label="分组名称" required hint={editor === 'edit' ? '分组名称用于配置身份，创建后不可更改。' : undefined}><Input disabled={busy} readOnly={editor === 'edit'} value={name} onChange={(_, data) => setName(data.value)} /></Field>
      <Field label="描述"><Textarea disabled={busy} value={description} onChange={(_, data) => setDescription(data.value)} /></Field>
      <fieldset disabled={busy}><legend>关联环境</legend>{choices.map(item => <Checkbox key={item} label={environments.includes(item) ? item : `${item}（当前不可选）`} disabled={!environments.includes(item)} checked={selected.includes(item)} onChange={(_, data) => setSelected(data.checked === true ? [...selected, item] : selected.filter(value => value !== item))} />)}</fieldset>
      <p>{editor === 'create' ? '已有同名配置文件会继承该分组的环境。' : '组内配置文件继承分组环境；已有草稿或发布历史的环境不能移除。'}环境变更不会自动发布配置。</p>
      {actionError && <p role="alert" className={style.error}>{actionError}</p>}
    </DialogContent><DialogActions><Button disabled={busy} onClick={() => setEditor(undefined)}>取消</Button><Button appearance="primary" disabled={busy} onClick={() => void save()}>保存</Button></DialogActions></DialogBody></DialogSurface></Dialog>
    <Dialog open={!!deleting} onOpenChange={(_, data) => { if (!data.open && !busy) setDeleting(undefined); }}><DialogSurface><DialogBody><DialogTitle>删除配置分组</DialogTitle><DialogContent><p>确认删除 {deleting?.group.name}？仅空分组可删除。</p>{actionError && <p role="alert" className={style.error}>{actionError}</p>}</DialogContent><DialogActions><Button disabled={busy} onClick={() => setDeleting(undefined)}>取消</Button><Button appearance="primary" disabled={busy} onClick={() => void remove()}>删除</Button></DialogActions></DialogBody></DialogSurface></Dialog>
  </main>;
}
