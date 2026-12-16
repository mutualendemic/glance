import { useEffect, useState } from 'preact/hooks';

export type AppLanguage = 'pt-PT' | 'en-GB';
const KEY = 'glance:language:v1';
const translations: Record<string, Record<string, string>> = {
  'pt-PT': {
    'Dashboard settings': 'Definições do painel', 'Account and dashboard settings': 'Definições da conta e do painel', 'Close settings': 'Fechar definições',
    'GLANCE ACCOUNT': 'CONTA GLANCE', 'Changes are private to your Google account.': 'As alterações são privadas da sua conta Google.',
    'Sign out': 'Terminar sessão', 'Loading your settings…': 'A carregar as suas definições…', 'Settings saved. Applying your changes…': 'Definições guardadas. A aplicar alterações…',
    'Overview': 'Visão geral', 'Preferences': 'Preferências', 'Weather': 'Meteorologia', 'Stocks': 'Ações', 'Calendar': 'Calendário', 'World': 'Mundo', 'News': 'Notícias', 'Photos': 'Fotografias', 'Live streams': 'Transmissões em direto', 'Xtream': 'Xtream',
    'Dashboard sections': 'Secções do painel', 'Choose which pages appear in your dashboard rotation and navigation.': 'Escolha as páginas apresentadas na rotação e navegação do painel.',
    'Keep at least one section enabled. Use the arrows to set its dashboard order. Changes take effect after saving.': 'Mantenha pelo menos uma secção activa. Use as setas para definir a ordem. As alterações são aplicadas após guardar.',
    'On': 'Ativo', 'Off': 'Inativo', 'Units and clock format for your account.': 'Unidades e formato do relógio da sua conta.', 'Temperature': 'Temperatura', 'Clock': 'Relógio', 'Celsius': 'Celsius', 'Fahrenheit': 'Fahrenheit', '24-hour': '24 horas', '12-hour': '12 horas',
    'Language': 'Idioma', 'Use browser language': 'Usar idioma do navegador', 'Português (Portugal)': 'Português (Portugal)', 'English (UK)': 'Inglês (Reino Unido)',
    'Forecasts, local time, and city cards.': 'Previsões, hora local e cartões de cidades.', 'Watchlist, markets, and stock charts.': 'Lista de acompanhamento, mercados e gráficos de acções.', 'Calendar events and trip countdowns.': 'Eventos do calendário e contagens decrescentes para viagens.', 'World map, local clocks, and currencies.': 'Mapa-mundo, relógios locais e moedas.', 'Headlines from your RSS sources.': 'Manchetes das suas fontes RSS.', 'Photo slideshow and seasonal themes.': 'Apresentação de fotografias e temas sazonais.', 'Channels from your M3U playlists.': 'Canais das suas listas M3U.', 'Live TV and EPG from your providers.': 'Televisão em directo e guia de programação dos seus fornecedores.',
    'Add location': 'Adicionar localização', 'City name': 'Nome da cidade', 'Region or country': 'Região ou país', 'Timezone': 'Fuso horário', 'Map coordinates': 'Coordenadas do mapa', 'Choose on map': 'Escolher no mapa', 'Remove': 'Remover', 'No locations configured. Add one to get started.': 'Não há localizações configuradas. Adicione uma para começar.',
    'Save settings': 'Guardar definições', 'Save': 'Guardar', 'Cancel': 'Cancelar', 'Search': 'Pesquisar', 'Refresh': 'Actualizar', 'Previous': 'Anterior', 'Next': 'Seguinte', 'Today': 'Hoje', 'Close': 'Fechar', 'Settings': 'Definições',
    'Current time and weather': 'Hora local e meteorologia', 'Dashboard controls': 'Controlos do painel', 'Search weather location': 'Pesquisar localização meteorológica', 'Switch between Fahrenheit and Celsius': 'Alternar entre Fahrenheit e Celsius',
    'Card display metric': 'Métrica apresentada no cartão', 'Show absolute price change': 'Mostrar variação absoluta do preço', 'Absolute price change': 'Variação absoluta do preço', 'Show percentage change': 'Mostrar variação percentual', 'Percentage change': 'Variação percentual', 'Show total market cap': 'Mostrar capitalização bolsista total', 'Total market cap': 'Capitalização bolsista total', 'Light template on, tap to switch to dark': 'Tema claro activo; toque para mudar para escuro', 'Light template off, tap to switch to light': 'Tema escuro activo; toque para mudar para claro', 'Background animation on': 'Animação de fundo activa', 'Background static': 'Fundo estático', 'Temperature unit °': 'Unidade de temperatura °', 'Hard reload and clear cache': 'Recarregar e limpar a cache',
    '5-day forecast and air conditions': 'Previsão para 5 dias e condições do ar', 'UV Index': 'Índice UV', 'Dew Point': 'Ponto de orvalho', 'Live foreign exchange rates': 'Taxas de câmbio em tempo real', 'Loading live rate…': 'A carregar taxa em tempo real…',
    'Previous year': 'Ano anterior', 'Previous month': 'Mês anterior', 'Jump to today': 'Ir para hoje', 'Next month': 'Mês seguinte', 'Next year': 'Ano seguinte', 'Month view': 'Vista mensal', 'Selected day agenda': 'Agenda do dia seleccionado', 'No events': 'Sem eventos', 'All Day': 'Todo o dia', 'Toggle calendars': 'Alternar calendários', 'Calendar navigation and refresh': 'Navegação e actualização do calendário', 'Hard reload & clear cache': 'Recarregar e limpar a cache',
    'Search a city or place': 'Pesquisar cidade ou local', 'Use my location': 'Usar a minha localização', 'Matching places': 'Locais correspondentes', 'Interactive map. Drag or use arrow keys to move; click or press Enter to select.': 'Mapa interactivo. Arraste ou use as setas para mover; clique ou prima Enter para seleccionar.', 'Selected coordinates': 'Coordenadas seleccionadas', 'Close map': 'Fechar mapa', 'Zoom in': 'Aumentar zoom', 'Zoom out': 'Diminuir zoom', 'Current location': 'Localização actual',
    'Clear Sky': 'Céu limpo', 'Mostly Clear': 'Pouco nublado', 'Partly Cloudy': 'Parcialmente nublado', 'Overcast': 'Encoberto', 'Foggy': 'Com nevoeiro', 'Light Drizzle': 'Chuviscos fracos', 'Light Rain': 'Chuva fraca', 'Heavy Rain': 'Chuva forte', 'Thunderstorm': 'Trovoada', 'Snow': 'Neve', 'Same as yesterday': 'Igual a ontem', 'vs yesterday': 'face a ontem',
    'Feels': 'Sensação', 'H': 'Máx', 'L': 'Mín', '5-Day Forecast': 'Previsão para 5 dias', 'Air & Conditions': 'Ar e condições', 'Air Quality': 'Qualidade do ar', 'Moon & Tides': 'Lua e marés', 'NEXT TIDES': 'PRÓXIMAS MARÉS', 'Wave height': 'Altura das ondas', 'illuminated': 'iluminado', 'Waxing Crescent': 'Lua crescente', 'First Quarter': 'Quarto crescente', 'Waxing Gibbous': 'Lua gibosa crescente', 'Full Moon': 'Lua cheia', 'Waning Gibbous': 'Lua gibosa minguante', 'Last Quarter': 'Quarto minguante', 'Waning Crescent': 'Lua minguante', 'New Moon': 'Lua nova', 'Spring tide': 'Maré viva', 'Neap tide': 'Maré morta', 'Moderate tide': 'Maré moderada', 'Modelled sea level and waves · metres': 'Nível do mar e ondas modelados · metros', 'HOME': 'LOCAL', 'SAME': 'MESMA', 'Loading weather…': 'A carregar meteorologia…', 'Atmospheric data': 'Dados atmosféricos', 'Poor air quality': 'Qualidade do ar fraca', 'Sensitive air quality': 'Qualidade do ar sensível', 'Very high UV': 'UV muito elevado', 'High UV · Sunscreen': 'UV elevado · Protector solar', 'Very Unhealthy': 'Muito insalubre', 'Very High': 'Muito elevado', 'Muggy air': 'Ar abafado', 'Dry air': 'Ar seco', 'Rain likely': 'Probabilidade de chuva', 'Storms likely': 'Probabilidade de trovoadas', 'Snow likely': 'Probabilidade de neve', 'from tomorrow': 'a partir de amanhã', 'likely': 'provável', 'from': 'a partir de', 'Warming to': 'Subida até', 'Cooling to': 'Descida até', 'by': 'até', 'Dry through': 'Tempo seco até', 'Reduced vis': 'Visibilidade reduzida', 'Rain': 'Chuva', 'Storms': 'Trovoadas', 'tomorrow': 'amanhã', 'Windy': 'Ventoso', 'Breezy': 'Brisa', 'Muggy': 'Abafado', 'Dry': 'Seco', 'High': 'Elevado', 'Low': 'Baixo', 'Good': 'Bom', 'Moderate': 'Moderado', 'Sensitive': 'Sensível', 'Unhealthy': 'Insalubre', 'Hazardous': 'Perigoso', 'Crisp': 'Fresco', 'Comfy': 'Confortável', 'Mild': 'Suave', 'Humid': 'Húmido', 'Extreme': 'Extremo', 'Clear': 'Limpo', 'Sun': 'Sol', 'Moon': 'Lua', 'Live': 'Em directo', 'Loading': 'A carregar', 'Error': 'Erro', 'Unavailable': 'Indisponível',
    'Sunny': 'Ensolarado', 'Cloudy': 'Nublado',  'Wind': 'Vento', 'Feels like': 'Sensação térmica', 'Humidity': 'Humidade', 'AQI': 'Índice de qualidade do ar', 'Air quality': 'Qualidade do ar',   'Precipitation': 'Precipitação', 'Sunrise': 'Nascer do sol', 'Sunset': 'Pôr do sol',
    'Location detection unavailable.': 'A detecção da localização não está disponível.', 'Choose a nearby city': 'Escolha uma cidade próxima', 'Search failed': 'A pesquisa falhou', 'Loading…': 'A carregar…', 'Please try again.': 'Tente novamente.',

       'Auto-rotate paused': 'Rotação automática pausada', 'Next slide in': 'Próximo painel em',
    'Maximum temperature': 'Temperatura máxima', 'Minimum temperature': 'Temperatura mínima',   'Wind speed': 'Velocidade do vento',     'UV': 'UV', 'Visibility': 'Visibilidade', 'Pressure': 'Pressão',

    'Air conditions': 'Condições do ar', 'Current conditions': 'Condições actuais', '5-day forecast': 'Previsão para 5 dias',
    'Location detection unavailable. Add or select one of your configured locations below.': 'A detecção da localização não está disponível. Adicione ou seleccione uma das localizações configuradas abaixo.',
    'Earnings in': 'Resultados em', 'After Hours': 'Pós-mercado', 'MKT CAP': 'CAP. BOLSISTA', 'Stock watchlist': 'Lista de acções acompanhadas', 'Chart timeframe': 'Período do gráfico', 'No chart data available': 'Não há dados de gráfico disponíveis', 'Loading chart…': 'A carregar gráfico…', 'Earnings Today': 'Resultados hoje', 'Earnings Tomorrow': 'Resultados amanhã',
    'Light template: on (tap for dark)': 'Tema claro activo (toque para mudar para escuro)', 'Light template: off (tap for light)': 'Tema claro inactivo (toque para mudar para claro)',   'Background animation: On (tap for static)': 'Animação de fundo activa (toque para a parar)', 'Background animation: Static (tap for animation)': 'Fundo estático (toque para activar a animação)',
     '1 event': '1 evento',    'At least one weather location must remain.': 'Tem de manter pelo menos uma localização meteorológica.', 'At least one dashboard section must remain enabled.': 'Tem de manter pelo menos uma secção do painel activa.',
    'DRM keys unavailable': 'Chaves DRM indisponíveis', 'Stream playlist unavailable': 'Lista de transmissões indisponível', 'Stream unavailable': 'Transmissão indisponível', 'Unable to load streams.': 'Não foi possível carregar as transmissões.', 'Enable an M3U source in Dashboard settings to load channels.': 'Active uma fonte M3U nas definições do painel para carregar canais.', 'Browser status check': 'Verificação de disponibilidade no navegador', 'Checking browser status for M3U streams:': 'A verificar a disponibilidade das transmissões M3U no navegador:', 'No channels loaded.': 'Não foram carregados canais.', 'No compatible TV streams were found in this playlist.': 'Não foram encontradas transmissões de TV compatíveis nesta lista.',
    'Sign in': 'Iniciar sessão',
 'Your browser does not provide location access.': 'O seu navegador não permite aceder à localização.', 'Location access was denied. Search or choose a point on the map.': 'O acesso à localização foi recusado. Pesquise ou escolha um ponto no mapa.', 'Enter at least two characters to search.': 'Introduza pelo menos dois caracteres para pesquisar.', 'Location search is temporarily unavailable.': 'A pesquisa de localização está temporariamente indisponível.', 'No matching places found. Try a nearby city or a more specific name.': 'Não foram encontrados locais. Experimente uma cidade próxima ou um nome mais específico.',
      'Tap to play': 'Toque para reproduzir', 'Tap to resume': 'Toque para retomar', 'Pause stream': 'Pausar transmissão', 'Resume stream': 'Retomar transmissão', 'Mute this stream': 'Silenciar esta transmissão', 'Unmute this stream': 'Activar som desta transmissão',   'Session expired': 'Sessão expirada', 'Live video streams': 'Transmissões de vídeo em directo', 'Channels from your configured M3U playlist': 'Canais da lista M3U configurada', 'Number of M3U tiles to display': 'Número de mosaicos M3U a apresentar', 'M3U playlist': 'Lista de reprodução M3U', 'Pause rotation': 'Pausar rotação', 'Resume rotation': 'Retomar rotação', 'Auto-rotate': 'Rodar automaticamente', 'Auto-rotate panels': 'Rodar painéis automaticamente', 'Pause panel rotation': 'Pausar rotação de painéis', 'Previous stream panel': 'Painel anterior', 'Next stream panel': 'Painel seguinte', 'Show stream panel': 'Mostrar painel', 'Stream grid panels': 'Painéis da grelha', 'Recheck streams': 'Verificar novamente as transmissões', 'Loading the M3U channel list…': 'A carregar a lista de canais M3U…',
        'Unable to load market data': 'Não foi possível carregar os dados do mercado', 'Loading live quotes…': 'A carregar cotações em tempo real…',
    'Live day and night world map': 'Mapa-mundo diurno e nocturno em tempo real', 'World map controls': 'Controlos do mapa-mundo', 'Toggle flight routes': 'Alternar rotas de voo', 'Flight routes': 'Rotas de voo', 'Toggle Sun and Moon markers': 'Alternar marcadores do Sol e da Lua', 'Sun & Moon': 'Sol e Lua', 'Toggle International Space Station and orbit': 'Alternar Estação Espacial Internacional e órbita', 'ISS & orbit': 'EEI e órbita', 'Toggle recent earthquakes': 'Alternar sismos recentes', 'Earthquakes (M4.5+, 24h)': 'Sismos (M4,5+, 24 h)', 'Toggle Aurora Oval and geomagnetic Kp activity': 'Alternar oval auroral e actividade geomagnética Kp', 'Aurora Oval': 'Oval auroral', 'Toggle active tropical cyclones and hurricanes': 'Alternar ciclones tropicais e furacões activos', 'Tropical cyclones & hurricanes': 'Ciclones tropicais e furacões', 'Same time': 'Mesma hora', 'Lunar Day': 'Dia lunar',
    'Choose a channel': 'Escolha um canal', 'Choose an enabled Xtream source in Dashboard settings.': 'Escolha uma fonte Xtream activa nas definições do painel.', 'Add your Xtream provider in Dashboard settings.': 'Adicione o seu fornecedor Xtream nas definições do painel.', 'Choose a category to load its live channels.': 'Escolha uma categoria para carregar os canais em directo.', 'No live categories are available.': 'Não há categorias em directo disponíveis.', 'No live channels in this category.': 'Não há canais em directo nesta categoria.', 'Live TV categories': 'Categorias de televisão em directo', 'Live TV & EPG': 'Televisão em directo e guia de programação', 'Choose which categories appear': 'Escolha as categorias apresentadas', 'Live playback and full programme guide': 'Reprodução em directo e guia completo de programação', 'Number of tiles to display': 'Número de mosaicos a apresentar', 'Search channels': 'Pesquisar canais', 'Search live channels': 'Pesquisar canais em directo', 'Xtream categories': 'Categorias Xtream', 'Choose visible categories': 'Escolher categorias visíveis', 'Save categories': 'Guardar categorias', 'Channels in category': 'Canais na categoria', 'Loading channels…': 'A carregar canais…', 'No current programme data': 'Não há dados do programa actual', 'Live channels': 'Canais em directo', 'Programme guide loading…': 'A carregar guia de programação…', 'Programme guide not loaded': 'Guia de programação não carregado', 'Live player and programme guide': 'Leitor em directo e guia de programação', 'Electronic programme guide': 'Guia electrónico de programação', 'Loading full EPG…': 'A carregar guia completo…', 'Refresh EPG for this category': 'Actualizar guia desta categoria', 'Current programme': 'Programa actual',
    'Loading shared album…': 'A carregar álbum partilhado…', 'Google Photos Frame': 'Moldura do Google Fotos', 'Unable to load album': 'Não foi possível carregar o álbum', 'No photos found': 'Não foram encontradas fotografias', 'Fetching photos & building collages': 'A obter fotografias e a criar colagens', 'Check that link sharing is enabled on your Google Photos album.': 'Verifique se a partilha por ligação está activa no álbum do Google Fotos.',
    'Enter 4-digit PIN': 'Introduza o PIN de 4 dígitos', 'of 4 digits entered': 'de 4 dígitos introduzidos', 'Clear PIN': 'Limpar PIN', 'Delete last digit': 'Apagar último dígito', 'Incorrect PIN': 'PIN incorrecto', 'Too many attempts. Try again later.': 'Demasiadas tentativas. Tente novamente mais tarde.', 'Connection error — try again': 'Erro de ligação — tente novamente', 'Sign in with Google': 'Iniciar sessão com o Google',
    'Headlines': 'Manchetes', 'Updated': 'Actualizado', 'Items': 'Itens', 'News feed': 'Fonte de notícias', 'Show': 'Mostrar', 'story pages': 'páginas de notícias', 'Previous stories': 'Notícias anteriores', 'Next stories': 'Notícias seguintes', 'No news feeds configured': 'Nenhuma fonte de notícias configurada', 'Set NEWS_FEEDS in Vercel Env Vars or .env.local to a JSON list of RSS feeds.': 'Configure NEWS_FEEDS nas variáveis de ambiente da Vercel ou em .env.local como uma lista JSON de fontes RSS.', 'Auto-rotate feeds': 'Rodar fontes automaticamente', 'Pause feed rotation': 'Pausar rotação das fontes', 'AI summary': 'Resumo por IA', 'Generating AI summary…': 'A gerar resumo por IA…', 'AI summary unavailable': 'Resumo por IA indisponível', 'Scan to open on your phone': 'Leia o código para abrir no seu telefone', 'No items': 'Sem itens', 'No featured story': 'Sem notícia em destaque', 'Waiting for stories': 'À espera de notícias', 'Hacker News': 'Hacker News', 'Network error': 'Erro de rede', 'Unable to load settings': 'Não foi possível carregar as definições', 'Unable to save settings': 'Não foi possível guardar as definições',   'Choose a place': 'Escolha um local',
    'Weather dashboard': 'Painel de meteorologia', 'Stocks dashboard': 'Painel de acções', 'Calendar dashboard': 'Painel de calendário', 'World Map dashboard': 'Painel do mapa-mundo', 'Headlines dashboard': 'Painel de notícias', 'Photos dashboard': 'Painel de fotografias', 'Live streams dashboard': 'Painel de transmissões em directo', 'Xtream live TV and EPG': 'Televisão Xtream em directo e guia de programação', 'Switch dashboard': 'Mudar de painel', 'Resume dashboard auto-rotation': 'Retomar rotação automática do painel', 'Pause dashboard auto-rotation': 'Pausar rotação automática do painel', 'Loading atmospheric data…': 'A carregar dados atmosféricos…', 'Waiting for connection': 'À espera de ligação', 'Using cached weather': 'A utilizar dados meteorológicos em cache',

     'Weather locations': 'Localizações meteorológicas', 'Search for a place or choose a point on the map. Search results fill the city, region, and time zone.': 'Pesquise um local ou escolha um ponto no mapa. Os resultados preenchem a cidade, região e fuso horário.',      'Add stock': 'Adicionar acção', 'Add symbol': 'Adicionar símbolo', 'Symbol': 'Símbolo', 'Label': 'Designação', 'Name': 'Nome', 'Format': 'Formato',  'Move up': 'Mover para cima', 'Move down': 'Mover para baixo', 'Add source': 'Adicionar fonte', 'Add feed': 'Adicionar feed', 'Add M3U source': 'Adicionar fonte M3U', 'Add Xtream provider': 'Adicionar fornecedor Xtream', 'Enabled': 'Activo', 'Disabled': 'Inactivo', 'Configured': 'Configurado', 'Not configured': 'Não configurado', 'Saved securely — enter a new URL to replace': 'Guardado em segurança — introduza um novo URL para substituir', 'Saved securely — leave blank to keep': 'Guardado em segurança — deixe em branco para manter',  'Saving…': 'A guardar…', 'Settings pages': 'Páginas de definições', 'Changes take effect after saving.': 'As alterações são aplicadas depois de guardar.',
        'Tomorrow': 'Amanhã', 'Yesterday': 'Ontem',     'Unable to load channels.': 'Não foi possível carregar os canais.',  'No playable channels remain; failed or unverified streams are hidden.': 'Não restam canais reproduzíveis; as transmissões falhadas ou não verificadas estão ocultas.',   'No streams passed the browser availability check. Failed, CORS-blocked, and timed-out streams are hidden.': 'Nenhuma transmissão passou na verificação do navegador. As transmissões falhadas, bloqueadas por CORS ou expiradas estão ocultas.',  'Portuguese TV channels from the M3UPT playlist': 'Canais de televisão portugueses da lista M3UPT',   'Unable to load the Xtream provider.': 'Não foi possível carregar o fornecedor Xtream.', 'Unable to connect to the Xtream provider.': 'Não foi possível estabelecer ligação ao fornecedor Xtream.', 'No categories are selected. Choose categories to change this.': 'Não estão seleccionadas categorias. Escolha categorias para alterar esta opção.',
             'Location search failed.': 'A pesquisa de localização falhou.', 'Unable to determine your current location.': 'Não foi possível determinar a sua localização actual.',


            'No summary returned': 'Não foi devolvido um resumo',          'Loading DASH': 'A carregar DASH', 'Loading manifest': 'A carregar manifesto', 'Starting video': 'A iniciar vídeo', 'Video data received': 'Dados de vídeo recebidos', 'DASH unsupported': 'DASH não suportado', 'HLS unsupported': 'HLS não suportado', 'DASH unavailable': 'DASH indisponível', 'HLS unavailable': 'HLS indisponível',
      'Weather (auto-rotate paused)': 'Meteorologia (rotação automática pausada)', 'Stocks (auto-rotate paused)': 'Acções (rotação automática pausada)', 'Calendar (auto-rotate paused)': 'Calendário (rotação automática pausada)', 'World Map (auto-rotate paused)': 'Mapa-mundo (rotação automática pausada)', 'Headlines (auto-rotate paused)': 'Notícias (rotação automática pausada)', 'Photos (auto-rotate paused)': 'Fotografias (rotação automática pausada)', 'Live streams (auto-rotate paused)': 'Transmissões em directo (rotação automática pausada)', 'Xtream live TV and EPG (auto-rotate paused)': 'Televisão Xtream e guia de programação (rotação automática pausada)', 'Unable to verify session — enter PIN to retry': 'Não foi possível verificar a sessão — introduza o PIN para tentar novamente',
    'United States': 'Estados Unidos', 'United Kingdom': 'Reino Unido', 'New Zealand': 'Nova Zelândia', 'South Africa': 'África do Sul',
    'Use your current location as the default, or choose from all configured locations below. Search results fill the city, region, and time zone.': 'Use a sua localização actual como predefinição ou escolha entre as localizações configuradas abaixo. Os resultados preenchem a cidade, região e fuso horário.',
    'Symbols shown in your watchlist and charts.': 'Símbolos apresentados na lista de acompanhamento e nos gráficos.',  'Currency': 'Moeda', 'Points': 'Pontos', 'Yield': 'Rendimento',
    'Choose the public-holiday calendar shown in your dashboard.': 'Escolha o calendário de feriados apresentado no painel.', 'Public holidays (select one or more)': 'Feriados (seleccione um ou mais)', 'Selected countries appear as separate public-holiday calendars. Your configured private calendars remain unchanged.': 'Os países seleccionados aparecem como calendários de feriados separados. Os calendários privados configurados não são alterados.',
    'World map, city clocks, and currency information.': 'Mapa-mundo, relógios das cidades e informação de moedas.', 'World locations use the cities configured on the Weather page.': 'As localizações do mapa-mundo utilizam as cidades configuradas na página Meteorologia.', 'Manage weather locations': 'Gerir localizações meteorológicas',
    'RSS sources': 'Fontes RSS', 'Saved URLs are encrypted and never returned to the browser. Leave a saved URL blank to keep it.': 'Os URLs guardados são encriptados e nunca são enviados de volta ao navegador. Deixe em branco um URL guardado para o manter.', 'Add RSS': 'Adicionar RSS', 'Feed URL': 'URL do feed',
    'Control whether your photos and seasonal slideshow appear in the dashboard.': 'Defina se as suas fotografias e apresentação sazonal aparecem no painel.', 'Photo albums and seasonal themes continue to use your dashboard’s configured photo source.': 'Os álbuns de fotografias e temas sazonais continuam a utilizar a fonte de fotografias configurada no painel.',
    'M3U sources': 'Fontes M3U', 'Playlist URLs are encrypted at rest; saved URLs are never returned to the browser.': 'Os URLs das listas são encriptados quando guardados e nunca são enviados de volta ao navegador.', 'Add playlist': 'Adicionar lista de reprodução', 'Playlist URL': 'URL da lista de reprodução',
    'Xtream providers': 'Fornecedores Xtream', 'Credentials are encrypted in MongoDB and are not returned by settings. Direct stream URLs, which may contain provider credentials, are sent to your browser for playback. Choose visible categories from the Xtream dashboard.': 'As credenciais são encriptadas no MongoDB e não são devolvidas pelas definições. Os URLs directos das transmissões, que podem conter credenciais do fornecedor, são enviados para o navegador para reprodução. Escolha as categorias visíveis no painel Xtream.', 'Add provider': 'Adicionar fornecedor', 'No Xtream providers configured.': 'Não há fornecedores Xtream configurados.', 'Base URL': 'URL base', 'Username': 'Nome de utilizador', 'Password': 'Palavra-passe',
     'Location detection unavailable. Choose a location from your configured list below.': 'A detecção da localização não está disponível. Escolha uma localização da lista configurada abaixo.', 'Location detection unavailable. Using your configured location list instead.': 'A detecção da localização não está disponível. Será utilizada a lista de localizações configuradas.',
    'Configure your Xtream account': 'Configure a sua conta Xtream', 'Credentials are stored encrypted. Direct stream URLs, which may contain provider credentials, are sent to your browser for playback.': 'As credenciais são guardadas encriptadas. Os URLs directos das transmissões, que podem conter credenciais do fornecedor, são enviados para o navegador para reprodução.', 'Checking Xtream configuration…': 'A verificar a configuração Xtream…', 'Choose a category · swipe to browse': 'Escolha uma categoria · deslize para navegar', 'Select the Xtream categories you want to show': 'Seleccione as categorias Xtream que pretende apresentar', 'Select all': 'Seleccionar tudo', 'Select none': 'Não seleccionar nenhuma', 'No matching channels.': 'Não foram encontrados canais correspondentes.', 'Channel matrix': 'Grelha de canais', 'Select a channel': 'Seleccione um canal', 'Select a channel to watch live.': 'Seleccione um canal para ver em directo.', 'No programme data for this channel.': 'Não há dados de programação para este canal.', 'Back': 'Voltar', 'Provider': 'Fornecedor', 'Tiles': 'Mosaicos', 'Categories': 'Categorias', 'Group': 'Grupo',
    'Preview already captured': 'Pré-visualização já capturada', 'Play': 'Reproduzir', 'Xtream request failed': 'O pedido Xtream falhou', 'stream error': 'erro de transmissão', 'MPEG-TS player could not be loaded': 'Não foi possível carregar o leitor MPEG-TS', 'HLS player could not be loaded': 'Não foi possível carregar o leitor HLS', 'categories': 'categorias', 'channels': 'canais', 'swipe to browse': 'deslize para navegar', 'Choose categories': 'Escolher categorias', 'available': 'disponíveis', 'Preparing channels': 'A preparar canais', 'LIVE': 'EM DIRECTO', 'Enable sound': 'Activar som', 'Mute': 'Silenciar', 'Close player': 'Fechar leitor', 'Playing': 'A reproduzir', 'EPG': 'Guia EPG', 'Full EPG': 'Guia completo', 'PROGRAMME GUIDE': 'GUIA DE PROGRAMAS', 'Programme': 'Programa', 'Connecting…': 'A ligar…', 'Capturing…': 'A capturar…', 'Waiting for preview streams to close…': 'A aguardar o fecho das pré-visualizações…', 'retrying in': 'a tentar novamente dentro de', 'Canvas is unavailable': 'A área de desenho não está disponível', 'Snapshot blocked by provider CORS': 'Captura bloqueada pelas regras CORS do fornecedor', 'No preview frame received': 'Não foi recebido nenhum fotograma de pré-visualização', 'Pausing on first frame…': 'A pausar no primeiro fotograma…', 'Preview unavailable': 'Pré-visualização indisponível', 'Loading one frame…': 'A carregar um fotograma…', 'Preview unsupported': 'Pré-visualização não suportada', 'Preview could not start': 'Não foi possível iniciar a pré-visualização', 'Preview cancelled': 'Pré-visualização cancelada', 'MPEG-TS playback is not supported in this browser.': 'Este navegador não suporta a reprodução MPEG-TS.', 'HLS playback is not supported in this browser.': 'Este navegador não suporta a reprodução HLS.', 'Tap play to start': 'Toque em reproduzir para iniciar',
      'Pre-Market': 'Pré-mercado',  'Markets': 'Mercados',  'Cap': 'Capitalização',
     'DASH playback error': 'Erro de reprodução DASH',  'Playing · waiting for picture': 'A reproduzir · à espera de imagem', 'HLS playback error': 'Erro de reprodução HLS',
       'Open featured story:': 'Abrir notícia em destaque:',  'network error': 'erro de rede', 'Unavailable ·': 'Indisponível ·',
    'Thunderstorm active': 'Trovoada activa',     'Cloud cover': 'Nebulosidade',


        'Public holidays': 'Feriados', 'West Pacific': 'Pacífico Ocidental', 'East Pacific': 'Pacífico Oriental', 'North Atlantic': 'Atlântico Norte', 'North Indian': 'Índico Norte', 'Northern Hemisphere': 'Hemisfério Norte', 'South Indian': 'Índico Sul', 'South Pacific': 'Pacífico Sul', 'South Atlantic': 'Atlântico Sul', 'Subsolar': 'Subsolar', 'Sublunar': 'Sublunar', 'Decl': 'Decl.', 'lit': 'iluminado', 'Sunlit': 'Ensolarado', 'Shadow': 'Na sombra', 'Winds': 'Ventos', 'alert': 'alerta', 'Red': 'Vermelho', 'Orange': 'Laranja', 'Yellow': 'Amarelo', 'Green': 'Verde', 'Nightside reach': 'Alcance do lado nocturno', 'Earthquake': 'Sismo', 'aftershock': 'réplica', 'aftershocks': 'réplicas', 'Depth': 'Profundidade', 'Home': 'Local', 'Age': 'Idade', 'Offline': 'Offline', 'Holidays': 'Feriados', 'Local': 'Local', 'Public holiday data is temporarily unavailable. Check your connection and retry.': 'Os dados dos feriados estão temporariamente indisponíveis. Verifique a ligação e tente novamente.', 'more': 'mais', 'Day': 'Dia', 'Holiday': 'Feriado', 'NOW': 'AGORA', 'Clear day': 'Dia livre', 'No events scheduled': 'Sem eventos programados', 'In': 'Em', 'left': 'restantes', 'events': 'eventos',

  },
  'en-GB': {
    'Dashboard settings': 'Dashboard settings', 'Preferences': 'Preferences', 'Weather': 'Weather', 'Stocks': 'Shares', 'News': 'News', 'Photos': 'Photos', 'Live streams': 'Live streams',
    'Sign out': 'Sign out', 'Temperature': 'Temperature', 'Language': 'Language', 'Use browser language': 'Use browser language', 'Português (Portugal)': 'Português (Portugal)', 'English (UK)': 'English (UK)',
    'Save': 'Save', 'Refresh': 'Refresh', 'Center': 'Centre', 'Color': 'Colour', 'Favorite': 'Favourite', 'Favorites': 'Favourites', 'Organize': 'Organise', 'Customized': 'Customised', 'Traveling': 'Travelling', 'Program': 'Programme', 'Sign in': 'Sign in',
  },
};

export function detectLanguage(): AppLanguage {
  const saved = typeof localStorage !== 'undefined' ? localStorage.getItem(KEY) : null;
  if (saved === 'pt-PT' || saved === 'en-GB') return saved;
  const browser = typeof navigator !== 'undefined' ? (navigator.languages || [navigator.language]).join(' ').toLowerCase() : '';
  return /(^|[ ,])pt([-,_]|$)/.test(browser) ? 'pt-PT' : 'en-GB';
}
export function saveLanguage(language: AppLanguage | 'auto') {
  if (language === 'auto') localStorage.removeItem(KEY);
  else localStorage.setItem(KEY, language);
  window.dispatchEvent(new Event('glance-language-change'));
}
export function getLanguagePreference(): AppLanguage | 'auto' {
  const value = localStorage.getItem(KEY);
  return value === 'pt-PT' || value === 'en-GB' ? value : 'auto';
}
const INLINE_WORDS = new Set(['Rain', 'Snow', 'Storms', 'tomorrow', 'Windy', 'Breezy', 'Muggy', 'Dry', 'High', 'Low', 'Good', 'Moderate', 'Sensitive', 'Unhealthy', 'Hazardous', 'Crisp', 'Comfy', 'Mild', 'Humid', 'Extreme', 'Clear', 'Foggy', 'Overcast', 'Sun', 'Moon', 'Live', 'Loading', 'Error', 'Unavailable']);

type InlineEntry = { pattern: string; replacement: string };
type TranslationIndex = {
  values: Set<string>;
  restore: Map<string, string>;
  inline: InlineEntry[];
};

const indexCache = new Map<AppLanguage, TranslationIndex>();

function isWordChar(char: string | undefined): boolean {
  return !!char && /[\p{L}\p{N}]/u.test(char);
}

// Replace whole words only, so short labels such as 'In' never bite into larger words.
function replaceStandalone(text: string, pattern: string, replacement: string): string {
  if (!pattern) return text;
  let output = '';
  let cursor = 0;
  while (cursor < text.length) {
    const at = text.indexOf(pattern, cursor);
    if (at < 0) {
      output += text.slice(cursor);
      break;
    }
    const startsWord = isWordChar(pattern[0]);
    const endsWord = isWordChar(pattern[pattern.length - 1]);
    const before = at > 0 ? text[at - 1] : '';
    const after = at + pattern.length < text.length ? text[at + pattern.length] : '';
    if ((!startsWord || !isWordChar(before)) && (!endsWord || !isWordChar(after))) {
      output += text.slice(cursor, at) + replacement;
      cursor = at + pattern.length;
    } else {
      output += text.slice(cursor, at + 1);
      cursor = at + 1;
    }
  }
  return output;
}

function buildIndex(language: AppLanguage): TranslationIndex {
  const table = translations[language];
  const other = translations[language === 'pt-PT' ? 'en-GB' : 'pt-PT'];
  const values = new Set<string>();
  const restore = new Map<string, string>();
  for (const source of Object.keys(table)) {
    const value = table[source];
    if (value) values.add(value);
  }
  // Recognise text already translated by the other language so switching needs no reload.
  for (const source of Object.keys(other)) {
    const value = other[source];
    if (!value) continue;
    const restored = table[source] || source;
    if (!restore.has(value)) restore.set(value, restored);
  }
  const inline: InlineEntry[] = [];
  for (const source of Object.keys(translations['pt-PT'])) {
    if (source.indexOf(' ') < 0 && !INLINE_WORDS.has(source)) continue;
    const portuguese = translations['pt-PT'][source];
    if (!portuguese) continue;
    if (language === 'pt-PT') {
      if (portuguese !== source) inline.push({ pattern: source, replacement: portuguese });
    } else if (source !== portuguese) {
      inline.push({ pattern: portuguese, replacement: table[source] || source });
    }
  }
  inline.sort((a, b) => b.pattern.length - a.pattern.length);
  const index: TranslationIndex = { values, restore, inline };
  indexCache.set(language, index);
  return index;
}

function getIndex(language: AppLanguage): TranslationIndex {
  return indexCache.get(language) || buildIndex(language);
}

function translateInline(text: string, language: AppLanguage): string {
  const index = getIndex(language);
  let result = text;
  for (const entry of index.inline) {
    if (result.indexOf(entry.pattern) < 0) continue;
    // Never expand text that already carries the translation: '1 evento' must not become '1 eventoo'.
    if (entry.replacement.indexOf(entry.pattern) === 0 && result.indexOf(entry.replacement) >= 0) continue;
    result = replaceStandalone(result, entry.pattern, entry.replacement);
  }
  return result;
}

export function translate(text: string, language = detectLanguage()): string {
  const table = translations[language];
  const direct = table[text];
  if (direct) return direct;
  const index = getIndex(language);
  // Switching languages without reloading: recognise strings previously translated by this module.
  const restored = index.restore.get(text);
  if (restored) return restored;
  // Text that is already a translation must stay untouched, otherwise substring rules feed on themselves.
  if (index.values.has(text)) return text;
  const inline = translateInline(text, language);
  if (inline !== text) return inline;
  if (language === 'en-GB') {
    return text.replace(/\b(color|colors|colored|coloring)\b/gi, function (word) { return word.replace(/color/i, function (part) { return part === part.toUpperCase() ? 'COLOUR' : part[0] === part[0].toUpperCase() ? 'Colour' : 'colour'; }); })
      .replace(/\b(center|centers|centered|centering)\b/gi, function (word) { return word.replace(/center/i, function (part) { return part === part.toUpperCase() ? 'CENTRE' : part[0] === part[0].toUpperCase() ? 'Centre' : 'centre'; }); })
      .replace(/\b(favorite|favorites|favorited)\b/gi, function (word) { return word.replace(/favorite/i, function (part) { return part === part.toUpperCase() ? 'FAVOURITE' : part[0] === part[0].toUpperCase() ? 'Favourite' : 'favourite'; }); })
      .replace(/\b(organize|organizes|organized|organizing)\b/gi, function (word) { return word.replace(/z(e|es|ed|ing)$/i, function (part) { return part.toLowerCase() === 'ze' ? 'se' : part.toLowerCase() === 'zes' ? 'ses' : part.toLowerCase() === 'zed' ? 'sed' : 'sing'; }); })
      .replace(/\bprogram\b/gi, function (word) { return word === word.toUpperCase() ? 'PROGRAMME' : word[0] === word[0].toUpperCase() ? 'Programme' : 'programme'; });
  }
  return text;
}

export function useLanguage(): AppLanguage {
  const [language, setLanguage] = useState<AppLanguage>(detectLanguage);
  useEffect(() => {
    const update = () => setLanguage(detectLanguage());
    window.addEventListener('glance-language-change', update);
    return () => window.removeEventListener('glance-language-change', update);
  }, []);
  return language;
}

// Translate text and accessible labels throughout the UI, including dynamically mounted dashboards.
export function installTranslations() {
  const apply = () => {
    const language = detectLanguage();
    document.documentElement.lang = language;
    const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
    let node: Node | null;
    while ((node = walker.nextNode())) {
      const parent = node.parentElement;
      if (parent && parent.closest('[data-no-translate="true"]')) continue;
      const value = node.nodeValue || '';
      const trimmed = value.trim();
      const result = translate(trimmed, language);
      if (trimmed && result !== trimmed) node.nodeValue = value.replace(trimmed, result);
    }
    document.querySelectorAll<HTMLElement>('[aria-label],[title],input[placeholder]').forEach((el) => {
      ['aria-label', 'title', 'placeholder'].forEach((attr) => {
        const value = el.getAttribute(attr);
        if (value) el.setAttribute(attr, translate(value, language));
      });
    });
  };
  let scheduled = false;
  const observer = new MutationObserver(() => {
    if (!scheduled) { scheduled = true; requestAnimationFrame(() => { scheduled = false; apply(); }); }
  });
  observer.observe(document.body, { childList: true, characterData: true, subtree: true });
  window.addEventListener('glance-language-change', apply);
  apply();
}
