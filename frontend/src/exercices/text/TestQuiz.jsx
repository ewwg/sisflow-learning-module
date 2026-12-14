import React, { useState, useEffect } from 'react';

/**
 * TestQuiz.jsx — формат text/test_quiz (демо).
 *
 * ВНИМАНИЕ: этот компонент — пилотный хардкодный тест по Go-горутинам. Он
 * оставлен в реестре как демонстрационный полигон, но должен работать в общей
 * обвязке Practice.jsx: принимать проп exercise (контент) и звать onComplete
 * по завершению, иначе кнопка «дальше» Practice.jsx:261-267 не сработает и
 * пользователь застрянет.
 *
 * Контракт:
 *   props: { exercise = {}, onComplete }
 *   exercise.questions?: [ { id, title, code?, options: [{id,text,correct}], explanation } ]
 *     — если задано, используется вместо хардкода.
 *   onComplete({ id, passed, score, total, attempts }) вызывается на финальном
 *     экране ровно один раз.
 *
 * Без exercise.questions компонент откатывается к встроенному демо по Go,
 * но всё равно зовёт onComplete на финальном экране.
 */

const DEFAULT_QUESTIONS = [
  {
    id: 1,
    title: "Что произойдет при записи в небуферизованный канал без горутины-получателя?",
    code: "ch := make(chan int)\nch <- 42 // Что здесь?",
    options: [
      { id: 'A', text: "Произойдет блокировка горутины (Deadlock)", correct: true },
      { id: 'B', text: "Значение запишется в буфер по умолчанию", correct: false },
      { id: 'C', text: "Компилятор выдаст ошибку синтаксиса", correct: false }
    ],
    explanation: "В Go запись в небуферизованный канал блокирует отправляющую горутину, пока другая горутина не начнет чтение."
  },
  {
    id: 2,
    title: "Какое ключевое слово используется для запуска новой горутины в Go?",
    code: "func main() {\n    worker()\n}",
    options: [
      { id: 'A', text: "async worker()", correct: false },
      { id: 'B', text: "go worker()", correct: true },
      { id: 'C', text: "spawn worker()", correct: false }
    ],
    explanation: "Ключевое слово go запускает функцию асинхронно в новом легком потоке."
  }
];

export default function TestQuiz({ exercise = {}, onComplete }) {
  const questions = (Array.isArray(exercise?.questions) && exercise.questions.length > 0)
    ? exercise.questions
    : DEFAULT_QUESTIONS;
  const exerciseId = exercise?.id || "test-quiz";

  const [screen, setScreen] = useState('setup');
  const [questionIndex, setQuestionIndex] = useState(1);
  const [score, setScore] = useState(0);
  const [selectedOption, setSelectedOption] = useState(null);
  const [attempts, setAttempts] = useState(0);
  const [completedFired, setCompletedFired] = useState(false);

  const currentQ = questions[questionIndex - 1];

  // Финальный экран: зовём onComplete ровно один раз.
  useEffect(() => {
    if (screen === 'results' && !completedFired) {
      setCompletedFired(true);
      const passed = score >= Math.ceil(questions.length / 2);
      if (typeof onComplete === 'function') {
        onComplete({ id: exerciseId, passed, score, total: questions.length, attempts });
      }
    }
  }, [screen, completedFired, score, attempts, questions.length, exerciseId, onComplete]);

  const handleSelect = (opt) => setSelectedOption(opt);

  const confirmAnswer = () => {
    if (!selectedOption) return;
    setAttempts((a) => a + 1);
    if (selectedOption.correct) setScore(score + 1);
    setScreen('feedback');
  };

  const nextStep = () => {
    setSelectedOption(null);
    if (questionIndex < questions.length) {
      setQuestionIndex(questionIndex + 1);
      setScreen('quiz');
    } else {
      setScreen('results');
    }
  };

  const startOver = () => {
    setSelectedOption(null);
    setQuestionIndex(1);
    setScore(0);
    setAttempts(0);
    setCompletedFired(false);
    setScreen('quiz');
  };

  const styles = {
    wrapper: {
      minHeight: '100vh',
      backgroundColor: '#0f172a',
      color: '#f8fafc',
      display: 'flex',
      alignItems: 'center',
      justifyContent: 'center',
      fontFamily: '-apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif',
      padding: '20px'
    },
    card: {
      width: '100%',
      maxWidth: '520px',
      backgroundColor: '#1e293b',
      borderRadius: '24px',
      padding: '32px',
      boxShadow: '0 20px 25px -5px rgba(0, 0, 0, 0.3)',
      border: '1px solid #334155',
      boxSizing: 'border-box'
    },
    title: {
      fontSize: '20px',
      fontWeight: 'bold',
      marginBottom: '20px',
      lineHeight: '1.4'
    },
    codeBox: {
      backgroundColor: '#0b0f19',
      border: '1px solid #334155',
      borderRadius: '12px',
      padding: '16px',
      fontFamily: 'monospace',
      fontSize: '13px',
      color: '#818cf8',
      marginBottom: '20px',
      whiteSpace: 'pre-wrap',
      overflowX: 'auto'
    },
    // ИСПРАВЛЕНО: width изменено со 100vw на 100%
    optionBtn: (isSelected) => ({
      width: '100%',
      display: 'flex',
      alignItems: 'center',
      gap: '12px',
      padding: '14px 16px',
      marginBottom: '10px',
      backgroundColor: isSelected ? 'rgba(99, 102, 241, 0.15)' : '#0f172a',
      border: isSelected ? '2px solid #6366f1' : '1px solid #334155',
      borderRadius: '14px',
      color: '#fff',
      cursor: 'pointer',
      textAlign: 'left',
      fontSize: '14px',
      boxSizing: 'border-box',
      transition: 'all 0.2s'
    }),
    actionBtn: (enabled) => ({
      width: '100%',
      padding: '16px',
      backgroundColor: enabled ? '#6366f1' : '#334155',
      color: enabled ? '#fff' : '#94a3b8',
      border: 'none',
      borderRadius: '14px',
      fontSize: '16px',
      fontWeight: 'bold',
      cursor: enabled ? 'pointer' : 'not-allowed',
      marginTop: '20px',
      boxSizing: 'border-box'
    })
  };

  return (
    <div style={styles.wrapper}>
      <div style={styles.card}>
        
        {/* 1. СТАРТ */}
        {screen === 'setup' && (
          <div style={{ textAlign: 'center' }}>
            <h1 style={{ fontSize: '24px', fontWeight: 'bold', marginBottom: '12px' }}>Горутины в Go</h1>
            <p style={{ color: '#94a3b8', fontSize: '14px', marginBottom: '24px' }}>Интерактивный тест из {questions.length} вопросов.</p>
            <button 
              style={styles.actionBtn(true)}
              onClick={() => { setScreen('quiz'); setQuestionIndex(1); setScore(0); }}
            >
              Начать тест
            </button>
          </div>
        )}

        {/* 2. ВОПРОС */}
        {screen === 'quiz' && (
          <div>
            <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: '12px', color: '#94a3b8', marginBottom: '16px', textTransform: 'uppercase', letterSpacing: '1px' }}>
              <span>Вопрос {questionIndex} из {questions.length}</span>
              <span style={{ color: '#818cf8' }}>Go Runtime</span>
            </div>
            
            <h2 style={styles.title}>{currentQ.title}</h2>

            {currentQ.code && (
              <div style={styles.codeBox}>{currentQ.code}</div>
            )}
            
            <div>
              {currentQ.options.map((opt) => {
                const isSelected = selectedOption?.id === opt.id;
                return (
                  <div 
                    key={opt.id}
                    onClick={() => handleSelect(opt)}
                    style={styles.optionBtn(isSelected)}
                  >
                    <span style={{ 
                      width: '26px', height: '26px', minWidth: '26px', display: 'flex', alignItems: 'center', justifyContent: 'center', 
                      borderRadius: '8px', background: isSelected ? '#6366f1' : '#1e293b', fontSize: '12px', fontWeight: 'bold' 
                    }}>
                      {opt.id}
                    </span>
                    <span style={{ flex: 1, wordBreak: 'break-word' }}>{opt.text.replace(/^[A-Z]\)\s*/, '')}</span>
                  </div>
                );
              })}
            </div>

            <button 
              style={styles.actionBtn(!!selectedOption)}
              disabled={!selectedOption}
              onClick={confirmAnswer}
            >
              Ответить
            </button>
          </div>
        )}

        {/* 3. ОБРАТНАЯ СВЯЗЬ */}
        {screen === 'feedback' && (
          <div>
            <div style={{ 
              padding: '20px', borderRadius: '16px', marginBottom: '20px',
              backgroundColor: selectedOption?.correct ? 'rgba(16, 185, 129, 0.1)' : 'rgba(244, 63, 94, 0.1)',
              border: `1px solid ${selectedOption?.correct ? '#10b981' : '#f43f5e'}`
            }}>
              <h3 style={{ fontSize: '16px', fontWeight: 'bold', marginBottom: '8px', color: selectedOption?.correct ? '#34d399' : '#fb7185' }}>
                {selectedOption?.correct ? '🎉 Верный ответ!' : '💡 Разбор ошибки'}
              </h3>
              <p style={{ fontSize: '14px', lineHeight: '1.5', color: '#cbd5e1' }}>
                {currentQ.explanation}
              </p>
            </div>
            <button style={styles.actionBtn(true)} onClick={nextStep}>
              {questionIndex < questions.length ? 'Следующий вопрос' : 'Посмотреть результаты'}
            </button>
          </div>
        )}

        {/* 4. РЕЗУЛЬТАТЫ */}
        {screen === 'results' && (
          <div style={{ textAlign: 'center' }}>
            <h2 style={{ fontSize: '22px', fontWeight: 'bold', marginBottom: '8px' }}>Тест завершен!</h2>
            <p style={{ color: '#94a3b8', fontSize: '14px', marginBottom: '20px' }}>Ваш результат:</p>
            <div style={{ fontSize: '36px', fontWeight: '900', color: '#818cf8', marginBottom: '30px' }}>
              {score} / {questions.length}
            </div>
            <button style={styles.actionBtn(true)} onClick={() => setScreen('setup')}>
              Пройти заново
            </button>
          </div>
        )}

      </div>
    </div>
  );
}