import React, { createContext, useContext, useMemo } from 'react';

const SlotPhotoContext = createContext(null);

export function likeMatch(pattern, value) {
  const p = String(pattern);
  const v = String(value);
  if (!p.includes('%')) return p === v;
  const parts = p.split('%');
  let pos = 0;
  for (let i = 0; i < parts.length; i += 1) {
    const part = parts[i];
    if (part === '') continue;
    const idx = v.indexOf(part, pos);
    if (idx === -1) return false;
    if (i === 0 && idx !== 0) return false; 
    pos = idx + part.length;
  }
  if (!p.endsWith('%') && pos !== v.length) return false; 
  return true;
}

export function matchSlot(photo, slotDef) {
  if (!photo || !slotDef) return false;
  if (slotDef.code) return String(photo.code) === String(slotDef.code);

  const tags = Array.isArray(photo.tags) ? photo.tags : [];
  const tagsAll = Array.isArray(slotDef.tags_all) ? slotDef.tags_all : [];
  const likeAny = Array.isArray(slotDef.tags_like_any) ? slotDef.tags_like_any : [];

  for (const t of tagsAll) {
    if (!tags.includes(t)) return false;
  }
  if (likeAny.length > 0) {
    const hit = tags.some((tag) => likeAny.some((pat) => likeMatch(pat, tag)));
    if (!hit && slotDef.strict !== false) return false;
  }
  return true;
}

export function goldenRuleResolver(photos) {
  return function resolve(slotRef) {
    if (!slotRef) return null;

    // 1. Если передан прямой URL (начинается с / или http) — отдаем как есть
    if (typeof slotRef === 'string' && (slotRef.startsWith('/') || slotRef.startsWith('http'))) {
       return { src: slotRef, alt: '', code: '' };
    }

    // 2. Если передан просто код строкой (например "1692156044") или объект с кодом
    const codeToFind = typeof slotRef === 'object' ? slotRef.code : (/^\d+$/.test(slotRef) ? slotRef : null);
    if (codeToFind) {
       const hit = photos.find(p => String(p.code) === String(codeToFind));
       if (hit) return { src: hit.src, alt: hit.alt || '', code: hit.code };
    }

    // 3. Ищем по слоту (по тегам)
    const ref = typeof slotRef === 'string' ? { slot: slotRef } : slotRef;
    const def = ref.def || ref; 
    
    const hit = photos.find((p) => matchSlot(p, def));
    if (!hit) return null;
    return {
      src: hit.src || null,
      alt: ref.alt || hit.alt || `Фото ${hit.code}`,
      code: hit.code,
    };
  };
}

export function SlotPhotoProvider({ resolver, children }) {
  const value = useMemo(() => ({ resolve: resolver }), [resolver]);
  return (
    <SlotPhotoContext.Provider value={value}>
      {children}
    </SlotPhotoContext.Provider>
  );
}

export function useSlotPhoto(slotRef) {
  const ctx = useContext(SlotPhotoContext);
  return useMemo(() => {
    const ref = typeof slotRef === 'string' ? { slot: slotRef } : (slotRef || null);
    if (!ref) return { status: 'empty', photo: null };
    if (!ctx || typeof ctx.resolve !== 'function') return { status: 'no-resolver', photo: null };
    let photo = null;
    try {
      photo = ctx.resolve(ref) || null;
    } catch (err) {
      photo = null;
    }
    return { status: photo ? 'ok' : 'missing', photo };
  }, [ctx, slotRef]);
}

export function SlotPhoto({ slotRef, className = '', style, emptyText = 'Фото по слоту не найдено в БД' }) {
  const { status, photo } = useSlotPhoto(slotRef);
  if (status === 'ok' && photo && photo.src) {
    return <img className={`lf-photo ${className}`} src={photo.src} alt={photo.alt || ''} style={style} loading="lazy" />;
  }
  const note = status === 'no-resolver' ? 'Нет провайдера фото' : emptyText;
  return (
    <div className={`lf-photo lf-photo-empty ${className}`} style={{ display: 'flex', alignItems: 'center', justifyContent: 'center', background: '#eee', minHeight: 150, ...style }}>
      <span style={{ color: '#888', fontSize: 14 }}>{note}</span>
    </div>
  );
}

export default SlotPhotoContext;