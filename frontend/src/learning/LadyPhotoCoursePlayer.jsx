import React, { useState } from "react";
import { ladyPhotoLessons } from "../data/lessonsRegistry-lady-photo";

// Импорты компонентов
import PhotoSingleChoice from "../exercices/photo/PhotoSingleChoice";
import PhotoFillBlank from "../exercices/photo/PhotoFillBlank";
import PhotoTrueFalse from "../exercices/photo/PhotoTrueFalse";
import PhotoMatch from "../exercices/photo/PhotoMatch";
import DescribeOutfitQuiz from "../exercices/photo/DescribeOutfitQuiz";
import FlashcardsQuiz from "../exercices/photo/FlashcardsQuiz";

import "../learning/styles/index.css";

export default function LadyPhotoCoursePlayer() {
  const [lessonIdx, setLessonIdx] = useState(0);
  const [exerciseIdx, setExerciseIdx] = useState(0);
  const [finished, setFinished] = useState(false);

  const lesson = ladyPhotoLessons[lessonIdx];
  const exercise = lesson?.exercises[exerciseIdx];

  const nextExercise = () => {
    if (exerciseIdx < lesson.exercises.length - 1) setExerciseIdx(exerciseIdx + 1);
    else if (lessonIdx < ladyPhotoLessons.length - 1) { setLessonIdx(lessonIdx + 1); setExerciseIdx(0); }
    else setFinished(true);
  };

  const renderExercise = () => {
    if (!exercise) return null;
    // В плеере мы просто передаем exercise, фото в нем уже должны быть прямыми URL (или заглушками)
    const props = { exercise, onComplete: nextExercise };

    switch (exercise.format) {
      case "photo_single_choice": return <PhotoSingleChoice {...props} />;
      case "photo_fill_blank":    return <PhotoFillBlank {...props} />;
      case "photo_true_false":    return <PhotoTrueFalse {...props} />;
      case "photo_match":         return <PhotoMatch {...props} />;
      case "photo_describe":      return <DescribeOutfitQuiz {...props} />;
      case "photo_flashcards":    return <FlashcardsQuiz {...props} persistKey={`lady-${exercise.id}`} />;
      default:                    return <div>Неизвестный формат: {exercise.format}</div>;
    }
  };

  if (finished) return <div style={{ padding: 40, textAlign: "center" }}><h1>Курс пройден!</h1></div>;

  return (
    <div className="learning-page">
      <header className="learning-progress">
        <div className="learning-progress__inner">
          <div className="learning-progress__row">
            <span className="learning-progress__module">{lesson.title}</span>
            <span className="learning-progress__counter">Шаг {exerciseIdx + 1} / {lesson.exercises.length}</span>
          </div>
        </div>
      </header>
      <div className="learning-page__inner">
        <div className="learning-card">
          {renderExercise()}
        </div>
        <div style={{ marginTop: 24, textAlign: "center" }}>
          <button className="learning-button learning-button--secondary" onClick={nextExercise}>
            Пропустить / Дальше →
          </button>
        </div>
      </div>
    </div>
  );
}