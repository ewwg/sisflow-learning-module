const fs = require('fs');
const path = require('path');

const dir = path.join(__dirname, 'frontend/src/exercices/photo');

if (!fs.existsSync(dir)) {
  console.error('Папка frontend/src/exercices/photo не найдена. Запусти скрипт из корня проекта.');
  process.exit(1);
}

const files = fs.readdirSync(dir).filter(f => f.endsWith('.jsx'));
let count = 0;

files.forEach(file => {
  const filePath = path.join(dir, file);
  let content = fs.readFileSync(filePath, 'utf8');
  let original = content;

  // 1. Добавляем wrong_explanation в деструктуризацию (если там есть explanation)
  if (content.includes('explanation }')) {
    content = content.replace(/explanation\s*\}/g, 'explanation, wrong_explanation }');
  }
  
  // 2. Меняем логику вывода в JSX (там где {explanation && ...})
  if (content.includes('{explanation &&')) {
    content = content.replace(/\{explanation\s*&&/g, '{(isCorrect ? explanation : (wrong_explanation || explanation)) &&');
  }

  // 3. Меняем текст внутри тега (там где {explanation})
  if (content.includes('{explanation}')) {
    content = content.replace(/\{explanation\}/g, '{isCorrect ? explanation : (wrong_explanation || explanation)}');
  }

  // 4. Адаптируем переменные для SwipeReviewQuiz (там вместо isCorrect используется passed)
  if (file === 'SwipeReviewQuiz.jsx' && content.includes('isCorrect')) {
     content = content.replace(/isCorrect/g, 'passed');
  }

  // 5. Адаптируем переменные для TextureZoomQuiz (там нет isCorrect, есть проверка selected === answer)
  if (file === 'TextureZoomQuiz.jsx' && content.includes('isCorrect')) {
     content = content.replace(/isCorrect/g, '(selected === answer)');
  }

  if (content !== original) {
    fs.writeFileSync(filePath, content, 'utf8');
    console.log(`✅ Обновлен: ${file}`);
    count++;
  }
});

console.log(`\nГотово! Обновлено файлов: ${count}`);