const fs = require('fs');
const path = './learning/courses/womens-wardrobe-a1/config/default.json';

const data = JSON.parse(fs.readFileSync(path, 'utf8'));

// Правила: категория -> (массив подтипов)
const mapping = {
  'type:coat':      { cat: 'outerwear', sub: ['%coat%'] },
  'type:jacket':    { cat: 'outerwear', sub: ['%jacket%'] },
  'type:blazer':    { cat: 'outerwear', sub: ['%blazer%'] },
  'type:corset':    { cat: 'top',       sub: ['%corset%'] },
  'type:bag':       { cat: 'accessory', sub: ['%bag%', '%clutch%', '%tote%'] },
  'type:earrings':  { cat: 'accessory', sub: ['%earring%'] },
  'type:shirt_dress': { cat: 'dress',   sub: ['%shirt_dress%', '%shirtdress%'] },
  'type:skort':     { cat: 'bottom',    sub: ['%skort%'] },
};

for (const [slotName, query] of Object.entries(data.photo_slots)) {
  // Если слот имеет старый type:, заменяем на cat: + subtype:
  if (query.tags_all && query.tags_all.some(t => mapping[t])) {
    const newTagsAll = [];
    let newSubtypes = [];
    
    for (const tag of query.tags_all) {
      if (mapping[tag]) {
        newTagsAll.push('cat:' + mapping[tag].cat);
        newSubtypes.push(...mapping[tag].sub);
      } else {
        newTagsAll.push(tag);
      }
    }
    
    query.tags_all = [...new Set(newTagsAll)];
    if (newSubtypes.length > 0) {
      query.tags_like_any = [...new Set(newSubtypes)];
    }
  }

  // Делаем все слоты строгими
  if (query.tags_all || query.tags_like_any) {
    query.strict = true;
  }
}

fs.writeFileSync(path, JSON.stringify(data, null, 2), 'utf8');
console.log('✅ Все слоты обновлены! Теперь они используют cat: и strict: true');

