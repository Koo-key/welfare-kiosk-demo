# 주민센터 AI 복지 안내 (데모)

크롬·엣지·안드로이드 크롬에서 여는 복지 서비스 안내 앱입니다. 캐릭터가 질문을 읽어 주고, 말이나 버튼으로 답하면 맞는 서비스와 창구 번호·약도가 담긴 안내지를 보여 줍니다.

- 주민이 말한 내용은 저장하지 않으며, 이름·전화번호·주민번호·주소로 보이는 부분은 자동으로 지웁니다.
- 창구 번호·담당은 화면의 "직원 설정"에서 바꿉니다(설정은 그 기기에만 저장). 처음 비밀번호는 바로 바꿔 주세요.
- 센터 이름, 창구 배치, 단지 이름, 서비스 조건은 예시입니다.

## 미니PC에서 AI 쓰기 (AI 중계 프로그램)

`relay/` 폴더는 윈도우 미니PC에서 키오스크를 돌릴 때 쓰는 AI 중계 프로그램입니다. API 키를 웹페이지가 아니라 미니PC의 `settings.ini` 에만 두고, 하루 호출 횟수를 제한합니다. 키오스크 화면도 이 프로그램이 `http://localhost:8787` 로 보여 줍니다.

- 설치·사용법: [relay/사용설명서.md](relay/사용설명서.md)
- 윈도우 설치 묶음 만들기: `bash relay/build.sh` → `relay/dist/welfare-kiosk-relay.zip`
- 기본 AI: 제미나이 `gemini-3.1-flash-lite` (Google AI Studio 결제 단계 키). 바꾸기: `settings.ini` 의 `provider`(gemini, openai, anthropic, compatible, passthrough)와 `model`, `api_key`
