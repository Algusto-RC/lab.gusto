# Voz Lab Portable 1.2.0

Aplicativo para Windows 10/11 (x64). Extraia o ZIP inteiro para uma pasta em que você possa gravar e abra **VozLab.exe**. Não é necessário um instalador. O app abre uma aba do navegador, mas roda no computador, sem enviar os arquivos ou a referência de voz.

## Como usar

1. Abra o Voz Lab e espere o FFmpeg ficar pronto. Se o download for bloqueado, use o caminho de uma cópia portátil autorizada de ffmpeg.exe.
2. Selecione um ou mais arquivos. Para vídeos, o modo mais compatível sem recodificar a imagem é MP4/H.264. A ferramenta usa a primeira faixa de áudio.
3. Selecione os tratamentos conforme o problema:
   - **Ruído ambiente**: o modo leve usa FFmpeg. O modo neural usa DPDFNet a 48 kHz para atenuar ventilação, tráfego e outros sons não vocais. Comece entre 30% e 45%; aumente só depois de ouvir a prévia. Sons curtos e altos, como buzinas, podem continuar audíveis.
   - **Isolar voz principal**: forneça um áudio ou vídeo com 5 a 15 segundos da pessoa que deseja preservar, falando sozinha e de preferência no mesmo microfone. A referência vale para a fila. O VoxLock é condicionado a essa voz, não apenas à presença de qualquer fala. Falas sobrepostas, música e ecos ainda podem deixar resíduos ou distorcer o resultado.
4. Escolha o início da prévia e compare o mesmo trecho antes e depois. Para editar no CapCut, você pode exportar WAV 48 kHz/24 bits. Os modos neurais trabalham em mono.
5. Salve os resultados antes de encerrar pelo botão do aplicativo. Ele não substitui os arquivos originais. Amostras e intermediários são temporários; o botão de encerrar limpa a pasta de sessão.

Na primeira vez que ativar algum modo neural, o botão **Preparar motores neurais** baixa aproximadamente 115 MB, com verificação SHA-256. O pacote fica na pasta do app, então os próximos usos podem ser offline. Pode haver exigências de rede e políticas de execução no PC da empresa; se um download ou executável for bloqueado, consulte o suporte de TI em vez de contornar a política.

## Créditos do processamento

- FFmpeg: https://ffmpeg.org/ . O binário do Windows não acompanha este ZIP; o app baixa a distribuição da Gyan: https://www.gyan.dev/ffmpeg/builds/
- sherpa-onnx: https://github.com/k2-fsa/sherpa-onnx (Apache-2.0) e ONNX Runtime (MIT): https://github.com/microsoft/onnxruntime
- VoxLock, Arbaz Siddiqui: https://github.com/arbazsiddiqui/voxlock (Apache-2.0). Pesos derivados do REAL-TSE tfmap_context_causal_100, por Ke Zhang. Atribuição, detalhes e avisos: https://github.com/arbazsiddiqui/voxlock/blob/main/NOTICE
- DPDFNet: https://github.com/ceva-ip/DPDFNet (Apache-2.0). Motor e pesos neurais são baixados à parte, diretamente dos releases do sherpa-onnx.

## Código-fonte

Go 1.24, sem bibliotecas Go externas. Execute `go test ./...`. Build para Windows x64: `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -o VozLab.exe .`.

