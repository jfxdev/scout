# Scout

Interface própria sobre o [FreshRSS](https://freshrss.org) e o
[Gardarr](https://github.com/jfxdev/gardarr): assine feeds, aplique um **perfil**
que transforma publicações em fichas e acompanhe os torrents vinculados a elas.

- **Fichas** — página inicial: a grade de fichas, com uma aba por perfil. Cada
  aba tem endereço próprio (`/?perfil=<slug>`); sem perfil no endereço, abre a
  última aba vista no navegador ou, na falta dela, a primeira.
- **Feeds** — o FreshRSS continua responsável por coleta e assinaturas; o Scout
  lista, cadastra, renomeia, categoriza e remove inscrições pela API Google
  Reader e guarda qual perfil cada feed usa.
- **Perfis** — configuração reutilizável de interpretação e exibição por tipo de
  conteúdo. O primeiro é o **SpoonGirl**, para jogos.
- **Torrents** — pelo Gardarr: vincular um torrent existente, adicionar um magnet
  da publicação ou arquivo `.torrent` pessoal escolhendo o worker, acompanhar, pausar e retomar.

Associar um feed a um perfil nunca inicia download: toda adição é um ato
explícito do operador.

![Fichas por perfil](docs/screenshots/desktop-home.png)

![Ficha de jogo](docs/screenshots/desktop-ficha.png)

As imagens usam apenas dados sintéticos.

## Componentes

| Parte | Tecnologia |
|---|---|
| API e arquivos estáticos (mesma origem) | Go, SQLite (`/data/scout.db`) |
| Interface | React, TypeScript, Vite, shadcn/ui |
| Integrações | FreshRSS 1.30.4 (Google Reader API), Gardarr 1.3.1 (REST) |

FreshRSS e Gardarr são acessados somente pelo backend, em endereços definidos na
configuração. O navegador nunca recebe credenciais dessas integrações.

## Pré-requisitos para produção

1. **HTTPS** por um proxy reverso. `SCOUT_PUBLIC_URL` deve ser a origem usada no
   navegador; o Scout recusa `http` fora de `localhost`.
2. **Autenticação do operador**, em um dos modos:
   - `oidc` (recomendado): crie no provedor (por exemplo, Pocket ID) um cliente
     confidencial com o redirect URI
     `{SCOUT_PUBLIC_URL}/api/auth/oidc/callback` e informe quem pode entrar em
     `SCOUT_OIDC_ALLOWED_SUBJECTS` ou `SCOUT_OIDC_ALLOWED_EMAILS` (só e-mails
     verificados pelo provedor são aceitos).
   - `password`: senha única de operador. Gere o hash com
     `docker run --rm -i ghcr.io/jfxdev/scout:vAAAA.MM.DD hash-password` (a senha, de
     12 a 72 bytes — letras acentuadas contam como dois —, é lida da entrada padrão).
3. **FreshRSS** com a API habilitada e uma **senha de API** definida para a conta
   (Perfil → Gerenciamento da API). Não é a senha de login.
4. **Gardarr**: um token de API próprio para o Scout, com permissão de escrita.
   Anote a validade e renove antes de expirar.
5. **Imagem**: confira a visibilidade do pacote no GHCR após a primeira
   publicação; se for privado, torne-o público ou configure a credencial no
   host.

## Configuração

Todo segredo também pode ser lido de um arquivo com o sufixo `_FILE` (por
exemplo, `SCOUT_GARDARR_TOKEN_FILE=/run/secrets/gardarr_token`).

| Variável | Padrão | Uso |
|---|---|---|
| `SCOUT_PUBLIC_URL` | obrigatória | Origem pública, sem caminho |
| `SCOUT_AUTH_MODE` | obrigatória | `oidc` ou `password` |
| `SCOUT_OIDC_ISSUER_URL`, `SCOUT_OIDC_CLIENT_ID`, `SCOUT_OIDC_CLIENT_SECRET` | | Modo `oidc` |
| `SCOUT_OIDC_ALLOWED_SUBJECTS`, `SCOUT_OIDC_ALLOWED_EMAILS` | | Lista separada por vírgula; ao menos uma |
| `SCOUT_OPERATOR_PASSWORD_HASH` | | Hash bcrypt, modo `password` |
| `SCOUT_SESSION_TTL` | `12h` | Duração da sessão |
| `SCOUT_TRUST_PROXY` | `false` | `true` para limitar tentativas de login pelo IP informado pelo proxy |
| `SCOUT_FRESHRSS_URL`, `SCOUT_FRESHRSS_USER`, `SCOUT_FRESHRSS_API_PASSWORD` | | Integração FreshRSS |
| `SCOUT_GARDARR_URL`, `SCOUT_GARDARR_TOKEN` | | Integração Gardarr |
| `SCOUT_SYNC_INTERVAL` | `15m` | Intervalo de leitura dos feeds com perfil; `0` desliga |
| `SCOUT_ADDR` | `:8080` | Endereço de escuta |
| `SCOUT_DATA_DIR` | `/data` | Diretório do banco |

Sem a configuração de uma integração o Scout sobe e mostra que ela está
indisponível.

## Instalação na stack do FreshRSS

[`deploy/scout.compose.yaml`](deploy/scout.compose.yaml) traz o serviço a ser
acrescentado à stack; [`deploy/scout.env.example`](deploy/scout.env.example)
lista as variáveis, sem valores reais. Use sempre uma versão explícita.

O contêiner roda como `1000:1000`. Se a stack prepara diretórios com um
contêiner de inicialização, acrescente a ele o volume
`/data/docker/scout:/data/docker/scout` e a permissão:

```json
{ "path": "/data/docker/scout", "owner": 1000, "group": 1000, "recursive": true }
```

A imagem traz `HEALTHCHECK`; o HTTP expõe `/healthz` (processo vivo) e `/readyz`
(banco acessível). Uma integração fora do ar não derruba a prontidão.

**Backup:** copie o diretório de dados com o serviço parado, ou use
`sqlite3 scout.db ".backup destino.db"`.

## Como funciona

**Perfis e fichas.** O Scout distingue perfil (regra reutilizável), ficha de
jogo, edição, publicação de origem e torrent. Uma ficha pode ter várias edições
(plataforma, versão e tamanho diferentes) e cada edição, vários torrents.

- Reprocessar uma publicação atualiza os dados sem duplicar e preserva a
  edição e os vínculos: fichas já criadas não se juntam nem se separam. Só uma
  publicação que antes não era reconhecida e passa a ser ganha ficha nessa hora.
- Título igual não basta para juntar publicações: é preciso também o mesmo
  desenvolvedor ou a mesma capa, sem conflito de desenvolvedor ou ano. Se mais de
  uma ficha servir, só o ano desempata; na dúvida, ficam fichas separadas.
- Duas publicações só formam uma edição quando ambas informam a mesma versão,
  plataforma e tamanho. Edições podem ser movidas manualmente.
- Publicação que o perfil não reconhece não vira ficha sozinha; há a ação
  "Criar ficha".
- O perfil de jogos também lê o cabeçalho dos sites de repacks
  (`Genres/Tags`, `Company`/`Companies`, `Repack Size`, `Original Size`), e
  essas linhas deixam a descrição:
  - **Desenvolvedor**: todas as empresas, na ordem publicada e sem repetição.
    Esses sites não separam desenvolvedora de distribuidora nem seguem uma
    ordem fixa, então nenhuma é escolhida. Para juntar fichas, a lista inteira
    precisa coincidir.
  - **Tamanho**: o do download (`Repack Size`); `Original Size` só na falta
    dele. Variantes como `from 6.6 GB`, `11.2/11.7 GB` ou `43.7 or 53.7 GB` são
    exibidas como publicadas e comparadas pelo primeiro valor.
  - **Plataforma**: sem plataforma informada nem padrão no perfil, assume-se
    Windows (PC), salvo indício de console ou emulador: console no título,
    emulador de console citado pelo nome ou a palavra "emulador" na mesma linha
    de um console. Console citado só no texto não conta, porque descrições
    costumam dizer onde o jogo saiu antes.
  - **Ano**: só quando a publicação informa um rótulo de ano ou lançamento;
    não é deduzido.
- A associação feed–perfil acompanha mudanças de `http`/`https`, `www.` e barra
  final no endereço. Se o FreshRSS passar a informar outro endereço, associe o
  perfil novamente.
- Trocar o perfil de um feed vale para as próximas leituras; fichas já criadas
  permanecem. Remover a inscrição também não apaga fichas nem vínculos.
- O HTML do feed é reduzido a texto e campos estruturados; somente URLs `http`,
  `https` e magnet válidas chegam à interface. Endereços IP internos e nomes
  claramente locais (`localhost`, `.local`, `.internal` e afins) são
  descartados, mas o Scout não resolve DNS: um domínio público apontado para a
  rede interna passa. Imagens são carregadas pelo navegador direto da origem.

**Torrents.** Cada instância é identificada por worker e info-hash. Repetir um
envio não duplica a adição; quando a resposta do Gardarr é incerta, o Scout
consulta a lista antes de qualquer nova tentativa. Com o Gardarr ou um worker
fora do ar, o vínculo é mantido e exibido como indisponível. Se o torrent mudar
de instância, reatribua o vínculo na ficha.

**Origens de torrent.** No editor do perfil escolha pelo menos uma origem:
magnets e links HTTP(S) de arquivos `.torrent` das publicações da edição e/ou arquivo `.torrent` pessoal. Links anteriormente processados aparecem após reprocessar o feed. O Scout consulta o endereço sem credenciais, bloqueia destinos internos em cada resolução e redirecionamento e limita o arquivo a 5 MB. O
SpoonGirl começa com apenas links da publicação e categoria `Games`; perfis
antigos sem essa opção mantêm ambas as origens. O servidor também valida a
origem e não aceita magnet colado que não pertença à edição. Adicione pela
ficha, pela grade inicial ou pela lista de publicações; quando há várias edições,
escolha uma no diálogo. A migração atualiza a configuração do SpoonGirl e a
versão do banco: faça backup antes da implantação.

**Categoria.** O diálogo de adição vem com a categoria do perfil, que pode ser
trocada ali. O SpoonGirl sugere `Games`, a categoria de jogos do Gardarr; para
mudar, edite o perfil. O qBittorrent diferencia maiúsculas de minúsculas, então
o Scout mantém a grafia que já existe: primeiro uma usada pelos torrents do
worker escolhido (a informada, se for uma delas; senão a do Gardarr; senão a
mais usada), depois a do cadastro de categorias do Gardarr; sem nenhuma, envia o
que foi informado. Isso vale só para novas adições: torrents e vínculos existentes não
mudam. Uma categoria criada no qBittorrent sem torrents nem cadastro no Gardarr
não é vista.

## Limites conhecidos

- Um único operador; não há papéis.
- Não há automação de downloads, exclusão de torrents ou dados, perfil de vídeo
  nem leitor genérico.
- A leitura de cada feed alcança as publicações mais recentes (até 200 por
  ciclo).
- O limite de tentativas de login é por endereço (5/min) e global (30/min). Atrás
  de um proxy, defina `SCOUT_TRUST_PROXY=true` — somente se o Scout não for
  acessível sem passar por ele.
- No Gardarr 1.3.1, registrar um qBittorrent sem histórico de transferência
  falha (`failed to parse global ratio`). Não é um problema do Scout, mas afeta
  workers recém-instalados.

## Desenvolvimento

```sh
# backend
SCOUT_PUBLIC_URL=http://localhost:5173 SCOUT_AUTH_MODE=password \
SCOUT_OPERATOR_PASSWORD_HASH="$(printf '%s' 'uma-senha-local' | go run ./cmd/scout hash-password)" \
SCOUT_DATA_DIR=./data go run ./cmd/scout

# interface (proxy de /api para :8080)
cd web && npm ci && npm run dev
```

Testes:

```sh
go vet ./... && go test -race ./...
(cd web && npm run lint && npm test && npm run build)
docker build -t scout:dev . && python3 e2e/run.py   # ver e2e/README.md
```

## Versões

A pipeline publica `ghcr.io/jfxdev/scout` (amd64 e arm64) a cada push na `main`
que passe pelos testes. A tag Git, a release e a imagem usam o mesmo
identificador, a data da publicação em `America/Sao_Paulo`: `vAAAA.MM.DD` na
primeira do dia, depois `vAAAA.MM.DD.1`, `vAAAA.MM.DD.2` e assim por diante. As
versões `v0.x.y` já publicadas continuam válidas.

A tag é criada antes da imagem, para reservar o número. Se a publicação falhar no
meio, execute o job novamente: o mesmo commit reaproveita a tag, mesmo em outro
dia, e um commit já publicado não gera versão nova. Uma tag sem release indica
publicação incompleta. Não crie tags à mão.
