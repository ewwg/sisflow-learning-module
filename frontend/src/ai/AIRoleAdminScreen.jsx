import React, { useEffect, useMemo, useState } from "react";
import { apiFetch } from "../lib/api";
import "./ai-role-admin.css";

const emptyRole = { name: "", description: "", permissions: "[]" };
const emptyProvider = { id: "", name: "", type: "openrouter", base_url: "https://openrouter.ai/api/v1", credential_ref: "OPENROUTER_API_KEY", settings: "{}" };
const emptyModel = { id: "", provider_id: "", name: "", provider_model_id: "", parameters: "{}" };
const slug = (s) => s.toLowerCase().trim().replace(/[^a-z0-9]+/g, "_").replace(/^_+|_+$/g, "").slice(0, 64);

export default function AIRoleAdminScreen() {
    const [roles, setRoles] = useState([]);
    const [providers, setProviders] = useState([]);
    const [models, setModels] = useState([]);
    const [connectors, setConnectors] = useState([]);
    const [selected, setSelected] = useState("");
    const [assignedModel, setAssignedModel] = useState("");
    const [assignedConnectors, setAssignedConnectors] = useState([]);
    const [roleForm, setRoleForm] = useState(emptyRole);
    const [editing, setEditing] = useState(false);
    const [providerForm, setProviderForm] = useState(emptyProvider);
    const [modelForm, setModelForm] = useState(emptyModel);
    const [tab, setTab] = useState("roles");
    const [error, setError] = useState("");
    const [notice, setNotice] = useState("");
    const [busy, setBusy] = useState(false);

    const selectedRole = useMemo(() => roles.find((r) => r.id === selected), [roles, selected]);
    async function load(preferredId = "") {
        const [r, p, m, c] = await Promise.all([
            apiFetch("/api/v1/ai/admin/roles"), apiFetch("/api/v1/ai/admin/providers"),
            apiFetch("/api/v1/ai/admin/models"), apiFetch("/api/v1/ai/admin/connectors"),
        ]);
        setRoles(r.roles || []); setProviders(p.providers || []); setModels(m.models || []); setConnectors(c.connectors || []);
        if (preferredId) setSelected(preferredId);
        else if (!selected && r.roles?.length) setSelected(r.roles[0].id);
    }
    useEffect(() => { load().catch((e) => setError(e.message)); }, []);
    useEffect(() => {
        if (!selected) return;
        Promise.all([
            apiFetch(`/api/v1/ai/admin/roles/${encodeURIComponent(selected)}/model`),
            apiFetch(`/api/v1/ai/admin/roles/${encodeURIComponent(selected)}/connectors`),
        ]).then(([m, c]) => { setAssignedModel(m.model_id || ""); setAssignedConnectors(c.connector_ids || []); })
            .catch((e) => setError(e.message));
    }, [selected]);

    function beginCreate() { setEditing(false); setRoleForm(emptyRole); setSelected(""); }
    function beginEdit() {
        if (!selectedRole) return;
        setEditing(true); setRoleForm({ name: selectedRole.name, description: selectedRole.description || "", permissions: JSON.stringify(selectedRole.permissions || [], null, 2) });
    }
    async function saveRole(e) {
        e.preventDefault(); setBusy(true); setError(""); setNotice("");
        try {
            let savedRoleId = selected;
            const permissions = JSON.parse(roleForm.permissions);
            if (!Array.isArray(permissions)) throw new Error("Поле «Роль (Полномочия)» должно быть JSON-массивом.");
            if (editing) {
                await apiFetch(`/api/v1/ai/admin/roles/${encodeURIComponent(selected)}`, { method: "PUT", json: { ...roleForm, permissions } });
                setNotice("Роль обновлена.");
            } else {
                const id = slug(roleForm.name) || `role_${Date.now()}`;
                savedRoleId = id;
                await apiFetch("/api/v1/ai/admin/roles", { method: "POST", json: { id, ...roleForm, permissions } });
                setSelected(id); setNotice("Роль создана.");
            }
            await load(savedRoleId); setEditing(false);
        } catch (e2) { setError(e2.message); } finally { setBusy(false); }
    }
    async function setRoleVisibility(isUserFacing) {
        if (!selectedRole) return;
        setBusy(true); setError("");
        try {
            await apiFetch(`/api/v1/ai/admin/roles/${encodeURIComponent(selected)}`, {
                method: "PUT",
                json: { name: selectedRole.name, description: selectedRole.description || "", permissions: selectedRole.permissions || [], is_user_facing: isUserFacing },
            });
            await load(); setNotice(isUserFacing ? "Роль доступна в AI-чате." : "Роль скрыта из AI-чата.");
        } catch (e) { setError(e.message); } finally { setBusy(false); }
    }

    async function saveModelAssignment() {
        if (!selected || !assignedModel) return;
        setBusy(true); setError("");
        try { await apiFetch(`/api/v1/ai/admin/roles/${encodeURIComponent(selected)}/model`, { method: "PUT", json: { model_id: assignedModel } }); setNotice("Модель назначена роли."); }
        catch (e) { setError(e.message); } finally { setBusy(false); }
    }
    async function toggleConnector(id, enabled) {
        setBusy(true); setError("");
        try {
            const url = `/api/v1/ai/admin/roles/${encodeURIComponent(selected)}/connectors/${encodeURIComponent(id)}`;
            await apiFetch(url, enabled ? { method: "PUT", json: {} } : { method: "DELETE" });
            setAssignedConnectors((old) => enabled ? [...new Set([...old, id])] : old.filter((x) => x !== id));
        } catch (e) { setError(e.message); } finally { setBusy(false); }
    }
    async function createProvider(e) {
        e.preventDefault(); setBusy(true); setError("");
        try { await apiFetch("/api/v1/ai/admin/providers", { method: "POST", json: { ...providerForm, settings: JSON.parse(providerForm.settings) } }); setProviderForm(emptyProvider); await load(); setNotice("Провайдер добавлен. Секрет хранится только во внешнем окружении."); }
        catch (e2) { setError(e2.message); } finally { setBusy(false); }
    }
    async function createModel(e) {
        e.preventDefault(); setBusy(true); setError("");
        try { await apiFetch("/api/v1/ai/admin/models", { method: "POST", json: { ...modelForm, parameters: JSON.parse(modelForm.parameters) } }); setModelForm(emptyModel); await load(); setNotice("Модель добавлена."); }
        catch (e2) { setError(e2.message); } finally { setBusy(false); }
    }

    return <main className="ai-role-admin">
        <header><h1>AI — управление ролями</h1><p>Роль определяется тремя полями. Модель, провайдер и коннекторы настраиваются отдельно.</p></header>
        <nav className="ai-role-admin__tabs">
            {[ ["roles","Роли"],["providers","Провайдеры"],["models","Модели"],["connectors","Коннекторы"] ].map(([id,label]) => <button key={id} className={tab===id?"active":""} onClick={()=>setTab(id)}>{label}</button>)}
        </nav>
        {error && <div className="ai-role-admin__error">{error}</div>}{notice && <div className="ai-role-admin__notice">{notice}</div>}
        {tab === "roles" && <div className="ai-role-admin__layout">
            <section className="ai-role-admin__list"><div className="ai-role-admin__list-head"><h2>Каталог ролей</h2><button onClick={beginCreate}>＋ Новая роль</button></div>
                {roles.map((r)=><button key={r.id} className={selected===r.id?"role-row selected":"role-row"} onClick={()=>{setSelected(r.id);setEditing(false);}}><strong>{r.name}</strong><small>{r.id}{r.is_system?" · системная":""}{!r.enabled?" · отключена":""}</small></button>)}
            </section>
            <section className="ai-role-admin__details">
                <h2>{editing ? "Редактирование роли" : selectedRole ? selectedRole.name : "Новая роль"}</h2>
                {(editing || !selectedRole) ? <form onSubmit={saveRole} className="ai-role-admin__form">
                    <label>Название<input required maxLength={120} value={roleForm.name} onChange={e=>setRoleForm({...roleForm,name:e.target.value})}/></label>
                    <label>Описание<textarea rows={7} value={roleForm.description} onChange={e=>setRoleForm({...roleForm,description:e.target.value})}/></label>
                    <label>Роль (Полномочия)<textarea rows={5} value={roleForm.permissions} onChange={e=>setRoleForm({...roleForm,permissions:e.target.value})}/><small>JSON-массив идентификаторов или описаний полномочий.</small></label>
                    <div className="ai-role-admin__actions"><button disabled={busy} type="submit">Сохранить</button><button type="button" className="secondary" onClick={()=>setEditing(false)}>Отмена</button></div>
                </form> : selectedRole && <>
                    <div className="ai-role-admin__role-summary"><p><b>Название</b><br/>{selectedRole.name}</p><p><b>Описание</b><br/>{selectedRole.description}</p><p><b>Роль (Полномочия)</b><br/><code>{JSON.stringify(selectedRole.permissions)}</code></p></div>
                    <button onClick={beginEdit}>Изменить три поля роли</button>
                    <div className="ai-role-admin__separate"><h3>Доступность роли</h3><label className="connector-row"><input type="checkbox" checked={selectedRole.is_user_facing !== false} disabled={busy} onChange={e=>setRoleVisibility(e.target.checked)}/><span><b>Показывать роль в AI-чате</b><small>Отдельная системная настройка, не поле карточки роли. Content Provider по умолчанию скрыт.</small></span></label></div>
                    <div className="ai-role-admin__separate"><h3>Назначение модели</h3><p>Единая цепочка: роль → модель → провайдер модели.</p><select value={assignedModel} onChange={e=>setAssignedModel(e.target.value)}><option value="">— модель не назначена —</option>{models.map(m=><option key={m.id} value={m.id}>{m.name} ({m.provider_id})</option>)}</select><button disabled={busy||!assignedModel} onClick={saveModelAssignment}>Сохранить назначение</button></div>
                    <div className="ai-role-admin__separate"><h3>Доступные коннекторы</h3>{connectors.map(c=><label className="connector-row" key={c.id}><input type="checkbox" checked={assignedConnectors.includes(c.id)} onChange={e=>toggleConnector(c.id,e.target.checked)}/><span><b>{c.name}</b><small>{c.description}</small></span></label>)}</div>
                </>}
            </section>
        </div>}
        {tab === "providers" && <section className="ai-role-admin__panel"><h2>Провайдеры</h2><p>В БД хранится только имя переменной окружения с секретом, не сам API-ключ.</p><ul>{providers.map(p=><li key={p.id}><b>{p.name}</b> · {p.type} · {p.credential_ref} · {p.enabled?"активен":"отключён"}</li>)}</ul><form className="ai-role-admin__form" onSubmit={createProvider}><h3>Добавить провайдера</h3>{[["id","ID"],["name","Название"],["base_url","Base URL"],["credential_ref","Переменная окружения с ключом"]].map(([k,l])=><label key={k}>{l}<input required value={providerForm[k]} onChange={e=>setProviderForm({...providerForm,[k]:e.target.value})}/></label>)}<label>Тип<select value={providerForm.type} onChange={e=>setProviderForm({...providerForm,type:e.target.value})}><option value="openrouter">OpenRouter</option><option value="openai-compatible">OpenAI-compatible</option></select></label><label>Настройки JSON<textarea value={providerForm.settings} onChange={e=>setProviderForm({...providerForm,settings:e.target.value})}/></label><button disabled={busy}>Добавить провайдера</button></form></section>}
        {tab === "models" && <section className="ai-role-admin__panel"><h2>Модели</h2><ul>{models.map(m=><li key={m.id}><b>{m.name}</b> · {m.provider_model_id} · provider: {m.provider_id}</li>)}</ul><form className="ai-role-admin__form" onSubmit={createModel}><h3>Добавить модель</h3>{[["id","ID модели"],["name","Название"],["provider_model_id","ID модели у провайдера"]].map(([k,l])=><label key={k}>{l}<input required value={modelForm[k]} onChange={e=>setModelForm({...modelForm,[k]:e.target.value})}/></label>)}<label>Провайдер<select required value={modelForm.provider_id} onChange={e=>setModelForm({...modelForm,provider_id:e.target.value})}><option value="">— выберите —</option>{providers.map(p=><option key={p.id} value={p.id}>{p.name}</option>)}</select></label><label>Параметры JSON<textarea value={modelForm.parameters} onChange={e=>setModelForm({...modelForm,parameters:e.target.value})}/></label><button disabled={busy}>Добавить модель</button></form></section>}
        {tab === "connectors" && <section className="ai-role-admin__panel"><h2>Реестр коннекторов</h2><p>Коннекторы регистрируются серверным кодом. Здесь отображаются их контракты и состояние.</p>{connectors.map(c=><article className="connector-card" key={c.id}><b>{c.name}</b><small>{c.id} · handler: {c.handler_key}</small><p>{c.description}</p><details><summary>JSON Schema</summary><pre>{JSON.stringify(c.input_schema,null,2)}</pre></details></article>)}</section>}
    </main>;
}
