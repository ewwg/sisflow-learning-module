import React from "react";
import { SlotPhotoProvider, goldenRuleResolver } from "../exercices/photo/photoSlotContext";

// Импорты (все 23)
import PhotoSingleChoice from "../exercices/photo/PhotoSingleChoice";
import PhotoFillBlank from "../exercices/photo/PhotoFillBlank";
import PhotoTrueFalse from "../exercices/photo/PhotoTrueFalse";
import PhotoMatch from "../exercices/photo/PhotoMatch";
import DescribeOutfitQuiz from "../exercices/photo/DescribeOutfitQuiz";
import FlashcardsQuiz from "../exercices/photo/FlashcardsQuiz";
import HotspotQuiz from "../exercices/photo/HotspotQuiz";
import ColorPaletteQuiz from "../exercices/photo/ColorPaletteQuiz";
import CapsuleBuilderQuiz from "../exercices/photo/CapsuleBuilderQuiz";
import LayeringBuilderQuiz from "../exercices/photo/LayeringBuilderQuiz";
import MoodboardQuiz from "../exercices/photo/MoodboardQuiz";
import SwipeReviewQuiz from "../exercices/photo/SwipeReviewQuiz";
import TextureZoomQuiz from "../exercices/photo/TextureZoomQuiz";
import TimelineQuiz from "../exercices/photo/TimelineQuiz";
import TrendCompareQuiz from "../exercices/photo/TrendCompareQuiz";
import VisualMatch from "../exercices/photo/VisualMatch";
import SingleChoice from "../exercices/text/SingleChoice";
import MultiSelect from "../exercices/text/MultiSelect";
import FillintheBlank from "../exercices/text/FillintheBlank";
import BugHunter from "../exercices/text/BugHunter";
import Categorization from "../exercices/text/Categorization";
import StepOrdering from "../exercices/text/StepOrdering";
import TestQuiz from "../exercices/text/TestQuiz";

// Error Boundary, чтобы падение одного компонента не ломало всю страницу
class ErrorBoundary extends React.Component {
  constructor(props) {
    super(props);
    this.state = { hasError: false, error: null };
  }
  static getDerivedStateFromError(error) {
    return { hasError: true, error };
  }
  render() {
    if (this.state.hasError) {
      return <div style={{ padding: 10, background: "#ffdddd", color: "red", fontSize: 12 }}>
        FAIL: {this.state.error.message}
      </div>;
    }
    return this.props.children;
  }
}

const COMPONENTS = [
  { id: "photo_single_choice", name: "Выбор по фото (F2)", C: PhotoSingleChoice },
  { id: "photo_fill_blank", name: "Заполни пропуск (F4)", C: PhotoFillBlank },
  { id: "photo_true_false", name: "Верно/Неверно (F3)", C: PhotoTrueFalse },
  { id: "photo_match", name: "Сопоставление (F5)", C: PhotoMatch },
  { id: "photo_describe", name: "Описание (F1)", C: DescribeOutfitQuiz },
  { id: "photo_flashcards", name: "Флешкарты (F6)", C: FlashcardsQuiz },
  
  { id: "hotspot", name: "Hotspot", C: HotspotQuiz },
  { id: "color_palette", name: "Color Palette", C: ColorPaletteQuiz },
  { id: "capsule_builder", name: "Capsule Builder", C: CapsuleBuilderQuiz },
  { id: "layering_builder", name: "Layering Builder", C: LayeringBuilderQuiz },
  { id: "moodboard", name: "Moodboard", C: MoodboardQuiz },
  { id: "swipe_review", name: "Swipe Review", C: SwipeReviewQuiz },
  { id: "texture_zoom", name: "Texture Zoom", C: TextureZoomQuiz },
  { id: "timeline", name: "Timeline", C: TimelineQuiz },
  { id: "trend_compare", name: "Trend Compare", C: TrendCompareQuiz },
  { id: "visual_match", name: "Visual Match", C: VisualMatch },
  
  { id: "single_choice", name: "Single Choice", C: SingleChoice },
  { id: "multi_select", name: "Multi Select", C: MultiSelect },
  { id: "fill_blank", name: "Fill in the Blank", C: FillintheBlank },
  { id: "bug_hunter", name: "Bug Hunter", C: BugHunter },
  { id: "categorization", name: "Categorization", C: Categorization },
  { id: "step_ordering", name: "Step Ordering", C: StepOrdering },
  { id: "test_quiz", name: "Test Quiz", C: TestQuiz },
];

// Фейковый контент, чтобы компонентам было что рисовать
const MOCK_EXERCISE = {
  id: "mock-1",
  prompt: "Это тестовый вопрос. Работает ли компонент?",
  photo: { slot: "mock-slot" },
  options: ["Вариант А", "Вариант Б", "Вариант В"],
  answer: 1,
  explanation: "Тестовое объяснение.",
  answers: ["ответ"],
  pairs: [{ photo: { slot: "mock-slot" }, label: "Метка" }],
  keywords: [{ re: "тест", label: "тест", weight: 1 }],
  cards: [{ photo: { slot: "mock-slot" }, title: "Тест", composition: "Тест" }]
};

export default function Sandbox() {
  // Резолвер-заглушка, чтобы всегда отдавал картинку-заглушку
  const mockResolver = () => ({ src: "https://placehold.co/400x300?text=Test+Photo", code: "mock" });

  return (
    <div style={{ padding: 40, maxWidth: 1000, margin: "0 auto" }}>
      <h1>Smoke Test (Проверка компонентов)</h1>
      <p style={{ color: "gray" }}>Если компонент красный — он сломан и требует правки пропсов.</p>

      <SlotPhotoProvider resolver={mockResolver}>
        <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: 20, marginTop: 20 }}>
          {COMPONENTS.map(({ id, name, C }) => (
            <div key={id} style={{ border: "1px solid #ccc", borderRadius: 8, padding: 16 }}>
              <h3 style={{ marginTop: 0 }}>{name}</h3>
              <div style={{ background: "#fafafa", padding: 10, minHeight: 150 }}>
                <ErrorBoundary>
                  {/* Передаем exercise и onComplete */}
                  <C exercise={MOCK_EXERCISE} onComplete={() => {}} />
                </ErrorBoundary>
              </div>
            </div>
          ))}
        </div>
      </SlotPhotoProvider>
    </div>
  );
}