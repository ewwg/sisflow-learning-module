import React, { useEffect, useRef, useState } from "react";
import { goldenRuleResolver } from "../exercices/photo/photoSlotContext";
import { apiFetch } from "../lib/api";

export default function PracticeTab() {
  const [topics, setTopics] = useState([]);
  const [photos, setPhotos] = useState([]);
  const [selectedTopic, setSelectedTopic] = useState(null);
  const [loading, setLoading] = useState(true);
  const [uploading, setUploading] = useState(false);

  const [editTopic, setEditTopic] = useState(null);
  const [editEx, setEditEx] = useState(null);

  const fileInputRef = useRef(null);
  const loadControllerRef = useRef(null);

  function load() {
    loadControllerRef.current?.abort();
    const controller = new AbortController();
    loadControllerRef.current = controller;
    setLoading(true);
    Promise.all([
      apiFetch("/api/v1/practice", { signal: controller.signal }),
      apiFetch("/api/v1/photos/dump", { signal: controller.signal })
    ]).then(([prac, ph]) => {
      if (controller.signal.aborted) return;
      setTopics(prac.topics || []);
      setPhotos(ph.photos || []);
    }).catch((err) => {
      if (err?.name !== "AbortError") alert(`Не удалось загрузить практику: ${err.message}`);
    }).finally(() => {
      if (!controller.signal.aborted) setLoading(false);
    });
  }

  useEffect(() => {
    load();
    return () => loadControllerRef.current?.abort();
  }, []);

  const handleFileUpload = (e) => {
    const file = e.target.files?.[0];
    if (!file) return;

    setUploading(true);
    const reader = new FileReader();
    
    reader.onload = async (ev) => {
      try {
        const json = JSON.parse(ev.target.result);
        if (!json.topics || !Array.isArray(json.topics)) {
          throw new Error("В файле нет массива 'topics'");
        }

        await apiFetch("/api/v1/practice/batch", {
          method: "POST",
          json,
        });
        
        alert("Загружено успешно!");
        load();
      } catch (err) {
        alert("Ошибка загрузки: " + err.message);
      } finally {
        setUploading(false);
        e.target.value = "";
      }
    };
    reader.readAsText(file);
  };

  const saveTopic = async (e) => {
    e.preventDefault();
    try {
      const parsedSlots = typeof editTopic.slots === "string" ? JSON.parse(editTopic.slots) : editTopic.slots;
      await apiFetch("/api/v1/practice", {
        method: "POST",
        json: { type: "topic", ...editTopic, slots: parsedSlots },
      });
      setEditTopic(null);
      load();
    } catch (err) {
      alert("Ошибка в JSON (Slots): " + err.message);
    }
  };

  const saveEx = async (e) => {
    e.preventDefault();
    if (!editEx) return;
    try {
      const parsedContent = typeof editEx.content === "string" ? JSON.parse(editEx.content) : editEx.content;
      
      // Убедимся, что level точно есть (по умолчанию 1)
      const finalLevel = editEx.level ? parseInt(editEx.level) : 1;

      await apiFetch("/api/v1/practice", {
        method: "POST",
        json: { type: "exercise", ...editEx, level: finalLevel, content: parsedContent },
      });
      setEditEx(null);
      load();
    } catch (err) {
      alert("Ошибка в JSON (Content): " + err.message);
    }
  };

  const deleteItem = async (type, id) => {
    if (!confirm(`Удалить ${id}?`)) return;
    await apiFetch(`/api/v1/practice/${encodeURIComponent(id)}?type=${encodeURIComponent(type)}`, { method: "DELETE" });
    load();
    if (type === "topic" && selectedTopic?.id === id) setSelectedTopic(null);
  };

  const renderPreview = (slotsJsonStr) => {
    if (!slotsJsonStr) return null;
    let slotsObj;
    try {
      slotsObj = typeof slotsJsonStr === "string" ? JSON.parse(slotsJsonStr) : slotsJsonStr;
    } catch {
      return <div style={{ color: "red", fontSize: 12 }}>Ошибка парсинга JSON</div>;
    }

    const resolver = goldenRuleResolver(photos);
    return (
      <div style={{ marginTop: 16, borderTop: "1px solid var(--line)", paddingTop: 16 }}>
        <h4 style={{ marginBottom: 8, fontSize: 14 }}>Предпросмотр:</h4>
        <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fill, minmax(120px, 1fr))", gap: 10 }}>
          {Object.entries(slotsObj).map(([slotName, def]) => {
            const resolved = resolver({ slot: slotName, def });
            return (
              <div key={slotName} style={{ border: "1px solid var(--line)", borderRadius: 8, overflow: "hidden" }}>
                {resolved && resolved.src ? (
                  <img src={resolved.src} alt={slotName} style={{ width: "100%", height: 120, objectFit: "cover" }} />
                ) : (
                  <div style={{ height: 120, background: "var(--soft)", display: "flex", alignItems: "center", justifyContent: "center", fontSize: 10 }}>Не найдено</div>
                )}
                <div style={{ padding: 4, fontSize: 11, background: "#fff", textAlign: "center" }}>
                  <strong>{slotName}</strong>
                  {resolved?.code && <div style={{ color: "var(--accent)" }}>code: {resolved.code}</div>}
                </div>
              </div>
            );
          })}
        </div>
      </div>
    );
  };

  if (loading) return <div>Загрузка…</div>;

  return (
    <div style={{ display: "flex", gap: 20, height: "70vh" }}>
      <input 
        type="file" 
        accept=".json" 
        ref={fileInputRef} 
        onChange={handleFileUpload} 
        style={{ display: "none" }} 
      />

      <div style={{ flex: 1, borderRight: "1px solid var(--line)", paddingRight: 20, overflowY: "auto" }}>
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 16 }}>
          <h3>Темы</h3>
          <div style={{ display: "flex", gap: 10 }}>
            <button 
              className="settings__btn" 
              style={{ background: "var(--soft)", color: "var(--ink)" }}
              onClick={() => fileInputRef.current?.click()}
              disabled={uploading}
            >
              {uploading ? "Загрузка..." : "Загрузить пачкой"}
            </button>
            <button className="settings__btn" onClick={() => setEditTopic({ id: "", title: "", description: "", slots: "{}" })}>+ Тема</button>
          </div>
        </div>
        {topics.map(t => (
          <div key={t.id} style={{ display: "flex", justifyContent: "space-between", alignItems: "center", padding: 10, background: selectedTopic?.id === t.id ? "var(--soft)" : "transparent", borderRadius: 8, marginBottom: 4 }}>
            <div onClick={() => setSelectedTopic(t)} style={{ flex: 1, cursor: "pointer" }}>
              <strong>{t.title}</strong> ({t.id})
              <div style={{ fontSize: 12, color: "var(--sub)" }}>{t.exercises.length} упражнений</div>
            </div>
            <button onClick={(e) => { e.stopPropagation(); setEditTopic({ ...t, slots: JSON.stringify(t.slots, null, 2) }); }} className="settings__btn" style={{ padding: "4px 8px" }}>✎</button>
          </div>
        ))}
      </div>

      <div style={{ flex: 2, overflowY: "auto", paddingLeft: 10 }}>
        {selectedTopic ? (
          <>
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 16 }}>
              <h3>Упражнения</h3>
              <button 
                className="settings__btn" 
                onClick={() => setEditEx({ id: "", topic_id: selectedTopic.id, format: "photo_single_choice", level: 1, content: "{}" })}
              >
                + Упражнение
              </button>
            </div>
            {selectedTopic.exercises.map(ex => (
              <div key={ex.id} style={{ padding: 10, borderBottom: "1px solid var(--line)", display: "flex", justifyContent: "space-between" }}>
                <div>
                  <strong>{ex.id}</strong> <span style={{ color: "var(--sub)" }}>[{ex.format}]</span>
                  <span style={{ fontSize: 12, marginLeft: 10, color: ex.level === 3 ? "red" : (ex.level === 2 ? "orange" : "green") }}>
                    {ex.level === 3 ? "Сложный" : (ex.level === 2 ? "Средний" : "Легкий")}
                  </span>
                </div>
                <div>
                  <button className="settings__btn" style={{ padding: "4px 8px" }} onClick={() => setEditEx({ ...ex, level: ex.level || 1, topic_id: selectedTopic.id, content: JSON.stringify(ex.content, null, 2) })}>✎</button>
                  <button className="settings__btn" style={{ padding: "4px 8px", marginLeft: 10, color: "red" }} onClick={() => deleteItem("exercise", ex.id)}>✕</button>
                </div>
              </div>
            ))}
          </>
        ) : (
          <div style={{ padding: 20, color: "var(--sub)" }}>Выберите тему слева</div>
        )}
      </div>

      {editTopic && (
        <div className="docs-modal">
          <form className="docs-modal__inner" onSubmit={saveTopic} style={{ maxWidth: 800 }}>
            <h3>Редактировать тему</h3>
            <label className="docs-modal__label">ID<input className="docs-modal__input" value={editTopic.id} onChange={e=>setEditTopic({...editTopic, id:e.target.value})} disabled={editTopic.title !== ""}/></label>
            <label className="docs-modal__label">Название<input className="docs-modal__input" value={editTopic.title} onChange={e=>setEditTopic({...editTopic, title:e.target.value})}/></label>
            <label className="docs-modal__label">Описание<input className="docs-modal__input" value={editTopic.description} onChange={e=>setEditTopic({...editTopic, description:e.target.value})}/></label>
            <label className="docs-modal__label">Slots (JSON)<textarea className="docs-modal__textarea" rows={6} value={typeof editTopic.slots === 'string' ? editTopic.slots : JSON.stringify(editTopic.slots, null, 2)} onChange={e=>setEditTopic({...editTopic, slots:e.target.value})}/></label>
            {renderPreview(editTopic.slots)}
            <div style={{ display: "flex", gap: 10, marginTop: 20 }}>
              <button type="submit" className="settings__btn">Сохранить</button>
              <button type="button" className="settings__btn" onClick={() => setEditTopic(null)}>Отмена</button>
            </div>
          </form>
        </div>
      )}

      {editEx && (
        <div className="docs-modal">
          <form className="docs-modal__inner" onSubmit={saveEx} style={{ maxWidth: 800 }}>
            <h3>Редактировать упражнение</h3>
            <label className="docs-modal__label">ID<input className="docs-modal__input" value={editEx.id} onChange={e=>setEditEx({...editEx, id:e.target.value})} disabled={!!editEx.content && editEx.id !== ""}/></label>
            
            <div style={{ display: "flex", gap: 16 }}>
              <label className="docs-modal__label" style={{ flex: 1 }}>Формат
                <select className="docs-modal__input" value={editEx.format} onChange={e=>setEditEx({...editEx, format:e.target.value})}>
                  <option value="photo_single_choice">Выбор по фото (F2)</option>
                  <option value="photo_fill_blank">Заполни пропуск (F4)</option>
                  <option value="photo_true_false">Верно/Неверно (F3)</option>
                  <option value="photo_match">Сопоставление (F5)</option>
                  <option value="photo_describe">Описание (F1)</option>
                  <option value="photo_flashcards">Флешкарты (F6)</option>
                  <option value="hotspot">Hotspot</option>
                </select>
              </label>

              <label className="docs-modal__label" style={{ flex: 1 }}>Уровень сложности
                <select className="docs-modal__input" value={editEx.level || 1} onChange={e=>setEditEx({...editEx, level: parseInt(e.target.value)})}>
                  <option value={1}>1 — Легкий</option>
                  <option value={2}>2 — Средний</option>
                  <option value={3}>3 — Сложный</option>
                </select>
              </label>
            </div>

            <label className="docs-modal__label">Content (JSON)<textarea className="docs-modal__textarea" rows={12} value={typeof editEx.content === 'string' ? editEx.content : JSON.stringify(editEx.content, null, 2)} onChange={e=>setEditEx({...editEx, content:e.target.value})}/></label>
            
            <div style={{ display: "flex", gap: 10, marginTop: 20 }}>
              <button type="submit" className="settings__btn">Сохранить</button>
              <button type="button" className="settings__btn" onClick={() => setEditEx(null)}>Отмена</button>
            </div>
          </form>
        </div>
      )}
    </div>
  );
}