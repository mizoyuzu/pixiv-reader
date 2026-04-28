import re
import traceback
from urllib.parse import quote

import requests
from flask import Flask, render_template, request, redirect, url_for

app = Flask(__name__)

# --- 定数定義 ---
SEARCH_API_URL = "https://www.pixiv.net/ajax/search/novels/{}?word={}&order=date_d&mode=all&p={}"
NOVEL_API_URL = "https://www.pixiv.net/ajax/novel/{}"
RANKING_API_URL = "https://www.pixiv.net/ranking.php?mode={}&content=novel&format=json&p={}"
RELATED_API_URL = "https://www.pixiv.net/ajax/novel/{}/recommend/init?limit=18"

HEADERS = {
    'User-Agent': 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/108.0.0.0 Safari/537.36',
    'Referer': 'https://www.pixiv.net/',
}

RANKING_MODES = {
    'daily':   'デイリー',
    'weekly':  'ウィークリー',
    'monthly': 'マンスリー',
    'rookie':  '新人',
}


# --- pixivノベルマークアップ → HTML変換 ---

def pixiv_to_html(text):
    """pixivノベルの独自マークアップをHTMLに変換して返す。"""
    if not text:
        return ''

    pages = text.split('[newpage]')
    html_pages = []

    for page_num, page_text in enumerate(pages, start=1):
        html_parts = []
        if page_num > 1:
            html_parts.append(
                f'<hr class="page-break">'
                f'<p class="page-num">- {page_num} -</p>'
            )

        for line in page_text.splitlines():
            # [chapter:タイトル] → <h2>
            line = re.sub(
                r'\[chapter:(.*?)\]',
                lambda m: f'<h2>{m.group(1)}</h2>',
                line,
            )
            # [[rb:漢字>読み]] → <ruby>
            line = re.sub(
                r'\[\[rb:(.*?)>(.*?)\]\]',
                lambda m: f'<ruby>{m.group(1)}<rt>{m.group(2)}</rt></ruby>',
                line,
            )
            # [[jumpuri:テキスト>URL]] → <a>
            line = re.sub(
                r'\[\[jumpuri:(.*?)>(.*?)\]\]',
                lambda m: f'<a href="{m.group(2)}" rel="noopener noreferrer">{m.group(1)}</a>',
                line,
            )
            # 画像タグはこのビューアでは非表示（画像埋め込みはブラウザ閲覧を要するため）
            line = re.sub(r'\[pixivimage:\d+(?:-\d+)?\]', '[画像]', line)
            line = re.sub(r'\[uploadedimage:\d+\]', '[画像]', line)

            html_parts.append(f'<p>{line}</p>')

        html_pages.append('\n'.join(html_parts))

    return '\n'.join(html_pages)


# --- ルーティング ---

@app.route('/')
def index():
    return render_template('index.html')


@app.route('/search')
def search():
    query = request.args.get('q', '')
    page = request.args.get('p', 1, type=int)

    if not query:
        return redirect(url_for('index'))

    encoded_query = quote(query)
    api_url = SEARCH_API_URL.format(encoded_query, encoded_query, page)

    try:
        response = requests.get(api_url, headers=HEADERS)
        response.raise_for_status()
        data = response.json()

        if data.get('error'):
            return render_template('error.html', message=f"APIエラー: {data.get('message', '不明なエラー')}")

        novels = data['body']['novel']['data']
        total = data['body']['novel']['total']
        has_next = (page * 60) < total

    except Exception as e:
        traceback.print_exc()
        return render_template('error.html', message=f"検索中にエラーが発生しました: {e}")

    return render_template('search.html',
        novels=novels,
        query=query,
        current_page=page,
        has_next=has_next,
        total=total,
    )


@app.route('/novel/<novel_id>')
def novel(novel_id):
    """小説の本文を表示するページ（pixiv AJAX APIを直接利用）"""
    api_url = NOVEL_API_URL.format(novel_id)

    try:
        response = requests.get(api_url, headers=HEADERS)
        response.raise_for_status()
        data = response.json()

        if data.get('error'):
            return render_template('error.html', message=f"APIエラー: {data.get('message', '不明なエラー')}")

        body = data['body']
        title = body.get('title', '不明')
        user_name = body.get('userName', '不明')
        word_count = body.get('characterCount', 0)
        raw_text = body.get('content', '')
        content = pixiv_to_html(raw_text)

        # タグ一覧（body.tags.tags[].tag）
        tags_raw = body.get('tags', {}).get('tags', [])
        tags = [t['tag'] for t in tags_raw if 'tag' in t]

        if not content.strip():
            raise ValueError("本文コンテンツの取得に失敗しました。ログインが必要な作品の可能性があります。")

    except Exception as e:
        traceback.print_exc()
        return render_template('error.html', message=f"ページの解析に失敗しました: {e}")

    return render_template('novel.html',
        title=title,
        user_name=user_name,
        word_count=word_count,
        tags=tags,
        novel_id=novel_id,
        content=content,
    )


@app.route('/ranking')
def ranking():
    """ランキング一覧ページ（デイリー/ウィークリー/マンスリー/新人）"""
    mode = request.args.get('mode', 'daily')
    page = request.args.get('p', 1, type=int)

    if mode not in RANKING_MODES:
        mode = 'daily'

    api_url = RANKING_API_URL.format(mode, page)

    try:
        response = requests.get(api_url, headers=HEADERS)
        response.raise_for_status()
        data = response.json()

        novels = []
        for item in data.get('contents', []):
            novels.append({
                'id': str(item.get('illust_id', '')),
                'title': item.get('title', ''),
                'userName': item.get('user_name', ''),
                'wordCount': item.get('word_count', 0),
                'rank': item.get('rank', 0),
            })

        has_next = data.get('next', False)

    except Exception as e:
        traceback.print_exc()
        return render_template('error.html', message=f"ランキングの取得中にエラーが発生しました: {e}")

    return render_template('ranking.html',
        novels=novels,
        mode=mode,
        mode_label=RANKING_MODES[mode],
        ranking_modes=RANKING_MODES,
        current_page=page,
        has_next=has_next,
    )


@app.route('/novel/<novel_id>/related')
def related(novel_id):
    """小説の関連作品一覧ページ"""
    # まず元の小説タイトルを取得
    try:
        novel_resp = requests.get(NOVEL_API_URL.format(novel_id), headers=HEADERS)
        novel_resp.raise_for_status()
        novel_data = novel_resp.json()
        source_title = novel_data['body'].get('title', '不明') if not novel_data.get('error') else '不明'
    except Exception:
        source_title = '不明'

    api_url = RELATED_API_URL.format(novel_id)
    try:
        response = requests.get(api_url, headers=HEADERS)
        response.raise_for_status()
        data = response.json()

        if data.get('error'):
            return render_template('error.html', message=f"APIエラー: {data.get('message', '不明なエラー')}")

        novels = []
        for item in data['body'].get('recommendNovels', []):
            novels.append({
                'id': str(item.get('id', '')),
                'title': item.get('title', ''),
                'userName': item.get('userName', ''),
                'wordCount': item.get('characterCount', item.get('wordCount', 0)),
                'tags': item.get('tags', []),
            })

    except Exception as e:
        traceback.print_exc()
        return render_template('error.html', message=f"関連作品の取得中にエラーが発生しました: {e}")

    return render_template('related.html',
        novels=novels,
        novel_id=novel_id,
        source_title=source_title,
    )


if __name__ == '__main__':
    app.run(host='0.0.0.0', port=5005, debug=False)
